package generator

import (
	"cmp"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"
	"golang.org/x/tools/go/packages"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// The import paths of Laravel's packages, which the names that funcKey
// gives Laravel's functions start with. dbPkg and middlewarePkg are in
// effects.go.
const (
	webPkg        = "go.laravel.com/web"
	routingPkg    = "go.laravel.com/routing"
	modelPkg      = "go.laravel.com/model"
	authPkg       = "go.laravel.com/auth"
	validationPkg = "go.laravel.com/validation"
	rulePkg       = "go.laravel.com/validation/rule"
	paginationPkg = "go.laravel.com/pagination"

	// maxDepth is how many of the application's own functions a handler is
	// followed through.
	maxDepth = 8
)

// builder documents one operation from its handler.
type builder struct {
	g *generator
	// route is the route being documented, and op the operation that the
	// walk fills in for one of its methods.
	route web.Route
	op    *spec.Operation

	// params are the path parameters, by name.
	params map[string]*spec.Parameter
	// status holds what the handler answers with, by status code.
	status map[int]*outcome
	// page is the handler's r.Page call, which becomes a page or cursor
	// parameter once the responses say which.
	page *paging
	// typeArgs are the handler's type arguments, when it has type
	// parameters and the source says which types they are.
	typeArgs map[*types.TypeParam]types.Type
	// following are the functions being walked, so recursion ends.
	following []*types.Func
	// errorsOnly is set while a middleware is walked: the request it reads
	// and the responses it passes on are the handler's to document.
	errorsOnly bool
	// signed marks an operation that a signed URL reaches.
	signed bool
	// declared are the responses that the handler's directives declare.
	declared []declared

	// layer is whose code is being walked: the index of a middleware in
	// the route's list, or the length of the list for the handler.
	layer int
	// inherited are the headers that the callers of the function being
	// walked chained onto its result: every response it builds has them.
	inherited []headerUse
	// passing are the headers that each middleware sets on the response
	// of next, by its layer, for each call of next that the walk reached.
	passing map[int][][]headerUse
	// declaredHeaders are the headers that the directives of the
	// middleware and the handler declare.
	declaredHeaders []placedHeader
}

// outcome is the responses of one status.
type outcome struct {
	// reasons say why the status is answered, one sentence for each cause.
	reasons []string
	// content holds each distinct body by media type.
	content map[string][]*spec.Schema
	// implied marks an error that the framework answers with, which an
	// explicit response of the same status replaces.
	implied bool
	// sources are the answers of the status, one for each response or
	// error that the walk found, with the headers each has.
	sources []source
}

// paging is a handler's call of r.Page or r.PageNamed. Whether it reads
// a page number or a cursor depends on the paginator the handler answers
// with, which isn't known until the walk ends, so the call is kept and
// pageParameter documents it then.
type paging struct {
	// name is the parameter's name, from a constant passed to PageNamed.
	// It is "" for r.Page, and for a name that isn't a constant: the
	// parameter is then named page or cursor, as the paginator is.
	name string
	// size is how many items a page holds, or 0 when the handler doesn't
	// pass a constant.
	size int64
}

// frame is one function or function literal being walked.
type frame struct {
	// body is the function or function literal being walked.
	body funcBody
	// args are the caller's arguments for the function's parameters, so a
	// helper such as respond(value any) documents the value it was given.
	args map[*types.Var]argument
	// typeArgs are the caller's type arguments.
	typeArgs map[*types.TypeParam]types.Type
	// assigned are the local variables assigned once, with the expression.
	assigned map[types.Object]ast.Expr
	// initial are the values that variables are declared with and never
	// assigned again, including those whose address is taken: what a
	// struct holds before the query string is read into it.
	initial map[types.Object]ast.Expr
	// statuses are the statuses that WithStatus gives responses, by the
	// call that builds the response.
	statuses map[*ast.CallExpr]int
	// media are the content types that WithHeader gives responses, by the
	// call that builds the response.
	media map[*ast.CallExpr]string
	// headers are the other headers set on responses, by the call that
	// builds the response, and bases those calls in the order of the
	// source. lost are the headers set on a response whose call can't be
	// found.
	headers map[*ast.CallExpr][]headerWrite
	bases   []*ast.CallExpr
	lost    []headerWrite
	// runtime are the responses given a status that isn't a constant, by
	// the call that builds the response.
	runtime map[*ast.CallExpr]bool
	// seen are the calls the walk reached, and used those among them
	// that it read a response from.
	seen, used map[*ast.CallExpr]bool
	// status replaces the success status of every response the function
	// builds, when the caller chained WithStatus onto the call.
	status int

	// mutated are the variables that are assigned after they are declared,
	// or whose address is taken: what a caller passed for one says nothing
	// of its value later.
	mutated map[types.Object]bool
	// fn is the function or literal whose statements are being walked.
	fn *ast.FuncType
	// errs is what each error variable may answer with, where the walk is.
	errs state
	// returns is what each result may answer with as an error.
	returns []causes
	// results and lits are what the calls and function literals walked so
	// far return.
	results map[*ast.CallExpr][]causes
	lits    map[*ast.FuncLit][]causes
	// refined are the tests for a missing row that are an if's condition.
	refined map[*ast.CallExpr]bool
}

// An argument is an expression that a caller passed for a parameter, with
// the frame it is written in. Its names mean what they do in the caller,
// not in the function being walked, so it is evaluated there: its type,
// its constant value, and the caller's own arguments behind it.
type argument struct {
	expr ast.Expr
	in   *frame
}

// info returns the type information of the package the function is in,
// which is the only one that knows the function's expressions.
func (f *frame) info() *types.Info { return f.body.pkg.TypesInfo }

// walk reads the body of a function for what it does with the request and
// which responses it builds, following the application's own functions.
func (b *builder) walk(decl funcDecl, call *ast.CallExpr, caller *frame, status int, set ...headerUse) []causes {
	fn, _ := decl.pkg.TypesInfo.Defs[decl.decl.Name].(*types.Func)
	if fn == nil || slices.Contains(b.following, fn) || len(b.following) >= maxDepth {
		return nil
	}
	b.following = append(b.following, fn)
	defer func() { b.following = b.following[:len(b.following)-1] }()

	// What the caller chained onto the call is on every response that
	// the function builds, and on those of the functions it calls.
	outer := b.inherited
	b.inherited = slices.Concat(outer, set)
	defer func() { b.inherited = outer }()

	return b.walkBody(decl.body(), status, func(f *frame) {
		if call != nil {
			b.bind(f, fn, call, caller)
		} else {
			maps.Copy(f.typeArgs, b.typeArgs)
		}
	})
}

// walkClosure reads a resolved function literal in a fresh frame with
// local variable collection scoped to the literal's body.
func (b *builder) walkClosure(pkg *packages.Package, lit *ast.FuncLit, typeArgs map[*types.TypeParam]types.Type) {
	b.walkBody(funcBody{pkg: pkg, typ: lit.Type, body: lit.Body}, 0, func(f *frame) {
		maps.Copy(f.typeArgs, typeArgs)
	})
}

// walkBody walks body in a fresh frame, calling init (when non-nil) to
// populate its arguments and type arguments before collecting locals and
// walking its statements.
func (b *builder) walkBody(body funcBody, status int, init func(*frame)) []causes {
	if body.body == nil {
		return nil
	}
	f := &frame{
		body:     body,
		args:     map[*types.Var]argument{},
		typeArgs: map[*types.TypeParam]types.Type{},
		assigned: map[types.Object]ast.Expr{},
		initial:  map[types.Object]ast.Expr{},
		statuses: map[*ast.CallExpr]int{},
		media:    map[*ast.CallExpr]string{},
		headers:  map[*ast.CallExpr][]headerWrite{},
		runtime:  map[*ast.CallExpr]bool{},
		seen:     map[*ast.CallExpr]bool{},
		used:     map[*ast.CallExpr]bool{},
		status:   status,
		mutated:  map[types.Object]bool{},
		fn:       body.typ,
		errs:     state{},
		results:  map[*ast.CallExpr][]causes{},
		lits:     map[*ast.FuncLit][]causes{},
		refined:  map[*ast.CallExpr]bool{},
	}
	if init != nil {
		init(f)
	}
	f.collect()

	b.stmts(f, body.body.List)
	b.unfollowed(f)

	return f.returns
}

// bind records the caller's arguments and type arguments.
func (b *builder) bind(f *frame, fn *types.Func, call *ast.CallExpr, caller *frame) {
	sig := fn.Signature()
	for i := range sig.Params().Len() {
		if i < len(call.Args) && (!sig.Variadic() || i < sig.Params().Len()-1) {
			f.args[sig.Params().At(i)] = argument{call.Args[i], caller}
		}
	}

	if id := calleeIdent(call); id != nil {
		if instance, ok := caller.info().Instances[id]; ok && sig.TypeParams() != nil {
			for i := range sig.TypeParams().Len() {
				f.typeArgs[sig.TypeParams().At(i)] = caller.resolve(instance.TypeArgs.At(i))
			}
		}
	}

	// A method of a generic type has the type's parameters, and the type
	// arguments are those of the value it is called on: Product, for
	// Box[Product]{}.Show(r).
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || sig.RecvTypeParams().Len() == 0 {
		return
	}
	selection := caller.info().Selections[sel]
	if selection == nil {
		return
	}
	if method, ok := selection.Obj().(*types.Func); ok {
		if args := receiverArgs(method); args.Len() == sig.RecvTypeParams().Len() {
			for i := range args.Len() {
				f.typeArgs[sig.RecvTypeParams().At(i)] = caller.resolve(args.At(i))
			}
		}
	}
}

// collect finds the variables assigned once and the statuses that
// WithStatus sets, before the calls are read.
func (f *frame) collect() {
	counts := map[types.Object]int{}
	declared := map[types.Object]bool{}
	assign := func(name ast.Expr, value ast.Expr) {
		if name == nil {
			return
		}
		id, ok := ast.Unparen(name).(*ast.Ident)
		if !ok {
			return
		}
		obj := f.info().ObjectOf(id)
		if obj == nil {
			return
		}
		declared[obj] = declared[obj] || f.info().Defs[id] != nil
		counts[obj]++
		f.assigned[obj] = value
	}

	ast.Inspect(f.body.body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			for i, name := range node.Lhs {
				var value ast.Expr
				if len(node.Lhs) == len(node.Rhs) {
					value = node.Rhs[i]
				}
				assign(name, value)
			}
		case *ast.ValueSpec:
			for i, name := range node.Names {
				var value ast.Expr
				if len(node.Names) == len(node.Values) {
					value = node.Values[i]
				}
				assign(name, value)
			}
		case *ast.IncDecStmt:
			assign(node.X, nil)
		case *ast.RangeStmt:
			assign(node.Key, nil)
			assign(node.Value, nil)
		case *ast.UnaryExpr:
			if id, ok := ast.Unparen(node.X).(*ast.Ident); ok && node.Op == token.AND {
				f.mutated[f.info().ObjectOf(id)] = true
			}
		}

		return true
	})
	for obj, count := range counts {
		// A parameter, or a variable of a function around this one, has a
		// value before its first assignment here.
		if count != 1 || f.assigned[obj] == nil || !declared[obj] {
			f.mutated[obj] = true
		} else {
			f.initial[obj] = f.assigned[obj]
		}
	}
	for obj := range f.mutated {
		delete(f.assigned, obj)
	}

	ast.Inspect(f.body.body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn := callee(f.info(), call)
		if fn == nil {
			return true
		}
		switch key := funcKey(fn); {
		case key == webPkg+".Response.WithHeader" && len(call.Args) == 2:
			f.wrote(call, receiver(call), true)
		case (key == "net/http.Header.Set" || key == "net/http.Header.Add") && len(call.Args) == 2:
			// res.Header.Set, and not the Header of the request or of
			// anything else.
			if sel, ok := ast.Unparen(receiver(call)).(*ast.SelectorExpr); ok && sel.Sel.Name == "Header" && isNamed(f.info().TypeOf(sel.X), webPkg, "Response") {
				f.wrote(call, sel.X, false)
			}
		}
		if funcKey(fn) != webPkg+".Response.WithStatus" || len(call.Args) != 1 {
			return true
		}
		base, _ := f.responseSource(receiver(call))
		status, ok := constInt(f.info(), call.Args[0])
		if !ok {
			if base != nil {
				f.runtime[base] = true
			}

			return true
		}
		if base != nil {
			// The outermost WithStatus is read first, and is the one that
			// the response keeps.
			if _, set := f.statuses[base]; !set {
				f.statuses[base] = int(status)
			}
		}

		return true
	})
}

// receiver returns the expression that a method call is made on, or nil
// for a call that selects no method, as a method expression's doesn't.
// The method may be selected inside parentheses: (res.WithStatus)(201).
func receiver(call *ast.CallExpr) ast.Expr {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}

	return sel.X
}

// responseSource returns the call that builds the response that expr
// holds, through the methods chained onto it and a variable it was
// assigned to. It returns nil when expr is nil or the call can't be found.
// direct is true when expr is chained onto the call itself, and false
// when a variable holds the response in between.
func (f *frame) responseSource(expr ast.Expr) (base *ast.CallExpr, direct bool) {
	direct = true
	for range 16 {
		switch e := ast.Unparen(expr).(type) {
		case *ast.Ident:
			value, ok := f.assigned[f.info().ObjectOf(e)]
			if !ok {
				return nil, false
			}
			expr, direct = value, false
		case *ast.CallExpr:
			fn := callee(f.info(), e)
			if fn == nil || !strings.HasPrefix(funcKey(fn), webPkg+".Response.") {
				return e, direct
			}
			expr = receiver(e)
		default:
			return nil, false
		}
	}

	return nil, false
}

// resolve replaces the function's type parameters in t with the caller's
// type arguments.
func (f *frame) resolve(t types.Type) types.Type {
	if f == nil || len(f.typeArgs) == 0 || t == nil {
		return t
	}

	switch t := t.(type) {
	case *types.TypeParam:
		if arg, ok := f.typeArgs[t]; ok {
			return arg
		}
	case *types.Pointer:
		return types.NewPointer(f.resolve(t.Elem()))
	case *types.Slice:
		return types.NewSlice(f.resolve(t.Elem()))
	case *types.Map:
		return types.NewMap(f.resolve(t.Key()), f.resolve(t.Elem()))
	case *types.Named:
		if t.TypeArgs() == nil {
			return t
		}
		args := make([]types.Type, t.TypeArgs().Len())
		for i := range args {
			args[i] = f.resolve(t.TypeArgs().At(i))
		}
		if instance, err := types.Instantiate(nil, t.Origin(), args, false); err == nil {
			return instance
		}
	}

	return t
}

// typeOf returns the type of expr, looking through a parameter to the
// caller's argument when the parameter's own type says nothing, as any
// does.
func (f *frame) typeOf(expr ast.Expr) types.Type {
	expr = ast.Unparen(expr)
	if id, ok := expr.(*ast.Ident); ok {
		if v, ok := f.info().ObjectOf(id).(*types.Var); ok {
			if arg, ok := f.args[v]; ok && arg.in != nil && isOpen(v.Type()) {
				return arg.in.typeOf(arg.expr)
			}
		}
	}

	return f.resolve(f.info().TypeOf(expr))
}

// isOpen reports whether t is an interface or a type parameter, whose
// value's type only the caller knows.
func isOpen(t types.Type) bool {
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}

	return types.IsInterface(t)
}

// result returns the type of call's first result.
func (f *frame) result(call *ast.CallExpr) types.Type {
	t := f.info().TypeOf(call)
	if tuple, ok := t.(*types.Tuple); ok {
		if tuple.Len() == 0 {
			return nil
		}
		t = tuple.At(0).Type()
	}

	return f.resolve(t)
}

// calleeIdent returns the identifier that names the function call calls.
func calleeIdent(call *ast.CallExpr) *ast.Ident {
	fun := ast.Unparen(call.Fun)
	switch indexed := fun.(type) {
	case *ast.IndexExpr:
		fun = ast.Unparen(indexed.X)
	case *ast.IndexListExpr:
		fun = ast.Unparen(indexed.X)
	}

	switch fun := fun.(type) {
	case *ast.Ident:
		return fun
	case *ast.SelectorExpr:
		return fun.Sel
	}

	return nil
}

// callee returns the function or method that call calls, or nil when it
// calls a function value or converts a type.
func callee(info *types.Info, call *ast.CallExpr) *types.Func {
	id := calleeIdent(call)
	if id == nil {
		return nil
	}
	fn, _ := info.Uses[id].(*types.Func)

	return fn
}

// funcKey names fn by its package and receiver, such as
// "go.laravel.com/web.Request.Validate".
func funcKey(fn *types.Func) string {
	fn = fn.Origin()
	if fn.Pkg() == nil {
		return fn.Name()
	}

	key := fn.Pkg().Path() + "."
	if recv := fn.Signature().Recv(); recv != nil {
		t := recv.Type()
		if ptr, ok := t.(*types.Pointer); ok {
			t = ptr.Elem()
		}
		if named, ok := types.Unalias(t).(*types.Named); ok {
			key += named.Obj().Name() + "."
		}
	}

	return key + fn.Name()
}

// constInt returns the integer that expr is to the compiler: a literal, a
// constant, or an expression of them. It reports false for anything else,
// such as a variable that is assigned a constant once: frame.constInt
// sees through those.
func constInt(info *types.Info, expr ast.Expr) (int64, bool) {
	return constInt64(info.Types[expr].Value)
}

// constInt64 returns a constant as an int64. It reports false for no
// constant, for one that isn't an integer, such as 1.0, and for one that
// an int64 can't hold.
func constInt64(value constant.Value) (int64, bool) {
	if value == nil || value.Kind() != constant.Int {
		return 0, false
	}

	return constant.Int64Val(value)
}

// constString returns the string that expr is to the compiler: a literal,
// a constant, or a concatenation of them. It reports false for anything
// else, which callers must tell from a constant "".
func constString(info *types.Info, expr ast.Expr) (string, bool) {
	value := info.Types[expr].Value
	if value == nil || value.Kind() != constant.String {
		return "", false
	}

	return constant.StringVal(value), true
}

// call documents what one call in a handler says about the operation, and
// returns what each of the call's results may answer with as an error.
func (b *builder) call(f *frame, call *ast.CallExpr) []causes {
	f.seen[call] = true
	fn := callee(f.info(), call)
	if fn == nil {
		if b.passes(f, call) {
			b.passing[b.layer] = append(b.passing[b.layer], b.from(f, call).headers)
		}

		return nil
	}
	arg := func(i int) ast.Expr {
		if i < len(call.Args) {
			return call.Args[i]
		}

		return nil
	}

	key := funcKey(fn)
	if results, known := b.effect(f, call, fn, key); known {
		return results
	}

	switch key {
	case webPkg + ".Fail":
		// The error answers with whatever it was given where it was made,
		// and each of those answers has the headers chained onto the call.
		held := f.causesOf(arg(0))
		set, known := b.sets(f, call)
		from := b.bare()
		if known {
			from = b.source(set...)
		}
		for _, one := range held {
			b.impliedFrom(from, one.status, one.reason)
		}
		if len(held) == 0 {
			for _, use := range set {
				b.g.warn(use.pos, fmt.Sprintf("the header %q is set on an error whose status isn't known here, so it isn't documented: declare it with //openapi:header", use.name))
			}
		}

	case webPkg + ".Request.Validate", webPkg + ".Request.ValidateIn":
		b.body(f.result(call), call.Pos(), true, nil)
	case webPkg + ".Request.ValidateInto":
		b.body(pointee(f, arg(0)), call.Pos(), true, f.passed(call, 1))
	case webPkg + ".Request.ValidateInInto":
		b.body(pointee(f, arg(1)), call.Pos(), true, f.passed(call, 2))
	case webPkg + ".Request.Bind":
		b.body(f.result(call), call.Pos(), false, nil)
	case webPkg + ".Request.BindInto":
		b.body(pointee(f, arg(0)), call.Pos(), false, nil)

	case webPkg + ".Request.Query":
		b.query(f.result(call), nil, call.Pos(), nil)
	case webPkg + ".Request.QueryInto":
		b.query(pointee(f, arg(0)), f.defaults(arg(0)), call.Pos(), f.passed(call, 1))
	case webPkg + ".Request.Page":
		b.paginate(f, "", arg(0))
	case webPkg + ".Request.PageNamed":
		name, _ := constString(f.info(), arg(0))
		b.paginate(f, name, arg(1))

	case webPkg + ".Request.PathInt":
		b.implied(http.StatusNotFound)
		if b.errorsOnly {
			break
		}
		if p := b.param(f, arg(0), "r.PathInt"); p != nil {
			p.Schema = &spec.Schema{Type: "integer", Format: "int64"}
		}
	case "strconv.Atoi":
		b.parsed(f, arg(0), 0, false)
	case "strconv.ParseInt", "strconv.ParseUint":
		// Only base 10 reads what a schema calls an integer.
		base, _ := f.constInt(arg(1))
		if bits, ok := f.constInt(arg(2)); ok && base == 10 {
			b.parsed(f, arg(0), int(bits), key == "strconv.ParseUint")
		}
	case modelPkg + ".FromRoute", modelPkg + ".Builder.FromRoute":
		b.bound(f, call, arg(1), nil)
	case modelPkg + ".FromRouteBy", modelPkg + ".Builder.FromRouteBy":
		b.bound(f, call, arg(1), arg(2))

	case webPkg + ".JSON":
		b.respond(f, call, http.StatusOK, "application/json", arg(0))
	case webPkg + ".Created":
		b.respond(f, call, http.StatusCreated, "application/json", arg(0))
	case webPkg + ".NoContent":
		b.respond(f, call, http.StatusNoContent, "", nil)
	case webPkg + ".Text":
		b.respond(f, call, http.StatusOK, "text/plain", nil)
	case webPkg + ".HTML":
		b.respond(f, call, http.StatusOK, "text/html", nil)
	case webPkg + ".Redirect", webPkg + ".RedirectRoute", webPkg + ".Back":
		b.respond(f, call, http.StatusFound, "", nil)
	case webPkg + ".File":
		b.file(f, call, arg(0), true)
	case webPkg + ".Download":
		b.file(f, call, cmp.Or(f.named(arg(1)), arg(0)), true)
	case webPkg + ".DiskFile":
		b.file(f, call, arg(1), true)
	case webPkg + ".DiskDownload":
		b.file(f, call, cmp.Or(f.named(arg(2)), arg(1)), true)
	case webPkg + ".Attachment", webPkg + ".StreamDownload":
		b.file(f, call, arg(0), false)
	case webPkg + ".Stream":
		b.respond(f, call, http.StatusOK, cmp.Or(f.media[call], "text/plain"), nil)
	case webPkg + ".Events", webPkg + ".StreamEvents":
		b.respond(f, call, http.StatusOK, "text/event-stream", nil)
	case webPkg + ".StreamJSON":
		b.streamJSON(f, call)

	case webPkg + ".Abort", webPkg + ".Abortf", webPkg + ".Errorf":
		status, ok := f.constInt(arg(0))
		if !ok {
			// Its headers go undocumented with it, and aren't reported
			// a second time.
			f.used[call] = true
			b.g.warn(call.Pos(), "the status isn't a constant, so the error response it sends isn't documented")
			return nil
		}
		var reason string
		if key != webPkg+".Abort" {
			if format := f.constant(arg(1)); format != nil && format.Kind() == constant.String {
				reason = message(constant.StringVal(format))
			}
		}
		b.failFrom(b.from(f, call), int(status), reason)
	case webPkg + ".Invalid", webPkg + ".InvalidErrors":
		b.impliedFrom(b.from(f, call), http.StatusUnprocessableEntity)

	default:
		if strings.HasPrefix(key, "go.laravel.com") {
			return nil
		}
		if decl, ok := b.g.funcs[fn.Origin()]; ok && followed(fn) {
			set, _ := b.sets(f, call)

			return b.walk(decl, call, f, f.statuses[call], set...)
		}
	}

	return nil
}

// followed reports whether one of the application's functions can say
// something about the operation: it takes the request, or it returns a
// response or an error.
func followed(fn *types.Func) bool {
	sig := fn.Signature()
	for v := range sig.Params().Variables() {
		if isNamed(v.Type(), webPkg, "Request") {
			return true
		}
	}
	for v := range sig.Results().Variables() {
		t := v.Type()
		if isNamed(t, webPkg, "Response") || isError(t) {
			return true
		}
		// A policy returns the function that decides, which may deny.
		if returned, ok := t.Underlying().(*types.Signature); ok && returned.Results().Len() > 0 && isError(returned.Results().At(returned.Results().Len()-1).Type()) {
			return true
		}
	}

	return false
}

// isNamed reports whether t, or what it points to, is the named type.
func isNamed(t types.Type, pkg, name string) bool {
	if t == nil {
		return false
	}
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)

	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == pkg && named.Obj().Name() == name
}

// pointee returns the type that the pointer expr points to.
func pointee(f *frame, expr ast.Expr) types.Type {
	if expr == nil {
		return nil
	}
	t := f.typeOf(expr)
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		return ptr.Elem()
	}

	return t
}

// defaults returns the values that the handler gave the fields of the
// struct that expr points to, before the query string was read into it.
func (f *frame) defaults(expr ast.Expr) map[string]any {
	unary, ok := ast.Unparen(expr).(*ast.UnaryExpr)
	if !ok || unary.Op != token.AND {
		return nil
	}
	value := ast.Unparen(unary.X)
	if id, ok := value.(*ast.Ident); ok {
		value = f.initial[f.info().ObjectOf(id)]
	}
	lit, ok := value.(*ast.CompositeLit)
	if !ok {
		return nil
	}

	defaults := map[string]any{}
	for _, element := range lit.Elts {
		pair, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		name, ok := pair.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if value, ok := constValue(f.info().Types[pair.Value].Value); ok {
			defaults[name.Name] = value
		}
	}

	return defaults
}

// constValue returns a constant as the JSON value it encodes to.
func constValue(value constant.Value) (any, bool) {
	if value == nil {
		return nil, false
	}

	switch value.Kind() {
	case constant.String:
		return constant.StringVal(value), true
	case constant.Bool:
		return constant.BoolVal(value), true
	case constant.Int:
		if n, exact := constant.Int64Val(value); exact {
			return n, true
		}
	case constant.Float:
		n, _ := constant.Float64Val(value)
		return n, true
	}

	return nil, false
}

// passed returns the rules that call passes after its first from
// arguments, or nil when it passes none and the struct's own Rules method
// is the one that runs.
func (f *frame) passed(call *ast.CallExpr, from int) *passed {
	if len(call.Args) <= from {
		return nil
	}

	return &passed{f: f, call: call, from: from}
}

// body documents the request body that the handler reads into t. given
// are the rules the handler passes for it, or nil when t's own are run.
func (b *builder) body(t types.Type, at token.Pos, validated bool, given *passed) {
	if t == nil || b.errorsOnly {
		return
	}
	b.implied(http.StatusUnprocessableEntity)
	if b.op.RequestBody != nil {
		b.g.warn(at, "the handler reads the request body more than once: only the first form is documented")
		return
	}

	if _, ok := t.Underlying().(*types.Struct); !ok && !b.g.isUnbound(t) {
		b.g.warn(at, fmt.Sprintf("the request body is read into %s, which isn't a struct: its schema accepts any value", typeName(t)))
	}
	if validated && hasMethod(t, "Authorize") {
		b.implied(http.StatusForbidden)
	}

	media := "application/json"
	if b.g.hasUpload(t, map[types.Type]bool{}) {
		media = "multipart/form-data"
	}
	content := spec.NewMap[*spec.MediaType]()
	// Bind checks that each value fits its field and runs no rule.
	m := request
	if !validated {
		m = bound
	}
	var schema *spec.Schema
	if given != nil {
		schema = b.g.form(t, given, at)
	}
	if schema == nil {
		schema = b.g.schema(t, m, at)
	}
	content.Set(media, &spec.MediaType{Schema: schema})
	b.op.RequestBody = &spec.RequestBody{Required: true, Content: content}
}

// hasMethod reports whether a value of type t, or a pointer to one, has
// the method name, declared on the type or promoted from a field it
// embeds. t is the type and not a pointer to it. An unexported name is
// never found, and a field of that name isn't a method.
func hasMethod(t types.Type, name string) bool {
	obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, nil, name)
	_, ok := obj.(*types.Func)

	return ok
}

// query documents the query string parameters that the handler reads into
// t. A parameter that fails its rules is dropped unless it is required, so
// only a required one can fail the request. given are the rules the
// handler passes for it, or nil when t's own are run.
func (b *builder) query(t types.Type, defaults map[string]any, at token.Pos, given *passed) {
	if t == nil || b.errorsOnly {
		return
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		if !b.g.isUnbound(t) {
			b.g.warn(at, fmt.Sprintf("the query string is read into %s, which isn't a struct: its parameters aren't documented", typeName(t)))
		}

		return
	}
	if hasMethod(t, "Authorize") {
		b.implied(http.StatusForbidden)
	}

	rules := b.g.rulesOf(t)
	if given != nil {
		rules = b.g.passedRules(t, given)
	}
	for _, field := range b.g.fields(st, request) {
		schema, required := b.g.property(field, request, rules)
		if value, ok := defaults[field.v.Name()]; ok {
			copied := *schema
			copied.Default = value
			schema = &copied
		}

		p := &spec.Parameter{Name: field.name, In: "query", Required: required, Schema: schema}
		// The description reads better beside the parameter's name than
		// inside its schema.
		copied := *schema
		p.Description, copied.Description = copied.Description, ""
		// A pointer only makes the parameter optional: a query string
		// can't send null.
		p.Schema = spec.NonNull(&copied)
		switch kind(field.v.Type()) {
		case kindArray:
			p.Name += "[]"
		case kindObject:
			p.Style, p.Explode = "deepObject", new(true)
		}
		if required {
			b.implied(http.StatusBadRequest)
		} else if !anyText(p.Schema) {
			// Laravel drops an optional parameter that doesn't fit its
			// type or fails a rule, and answers as if it wasn't sent. The
			// schema still says which values mean something.
			p.XLenient = true
			p.Description = strings.Join(nonEmpty([]string{p.Description, "Ignored when it isn't valid."}), "\n\n")
		}
		b.op.Parameters = append(b.op.Parameters, p)
	}
}

// anyText reports whether a parameter's schema takes any text, so that no
// value of it can be invalid.
func anyText(schema *spec.Schema) bool {
	plain := spec.Schema{Type: "string", Default: schema.Default, XRules: schema.XRules}
	if _, ok := schema.Type.(string); !ok {
		return false
	}
	a, _ := json.Marshal(schema)
	b, _ := json.Marshal(plain)

	return string(a) == string(b)
}

// paginate records the handler's call of r.Page or r.PageNamed, for
// finish to document as a query parameter. size is the argument that says
// how many items a page holds, or nil. A later call replaces an earlier
// one, and a middleware's call is ignored: the parameter is the handler's.
func (b *builder) paginate(f *frame, name string, size ast.Expr) {
	if b.errorsOnly {
		return
	}
	b.page = &paging{name: name}
	if size != nil {
		b.page.size, _ = constInt(f.info(), size)
	}
}

// param returns the path parameter that the constant expr names.
func (b *builder) param(f *frame, expr ast.Expr, reader string) *spec.Parameter {
	if expr == nil {
		return nil
	}
	name, ok := constString(f.info(), expr)
	if !ok {
		// A helper that takes the name is given it by its caller.
		if id, isIdent := ast.Unparen(expr).(*ast.Ident); isIdent {
			if v, isVar := f.info().ObjectOf(id).(*types.Var); isVar {
				if arg, bound := f.args[v]; bound && arg.in != nil {
					return b.param(arg.in, arg.expr, reader)
				}
			}
		}
		b.g.warn(expr.Pos(), fmt.Sprintf("the parameter that %s reads isn't a constant, so its type isn't documented", reader))

		return nil
	}

	p := b.params[name]
	if p == nil {
		b.g.warn(expr.Pos(), fmt.Sprintf("%s reads the parameter %q, which the route %s doesn't have", reader, name, b.route.URI))
	}

	return p
}

// parsed documents a path parameter that the handler parses as an integer
// of bits bits with strconv: text is r.PathValue("id"), or a variable that
// holds it. What the handler answers when the text isn't a number is its
// own to say.
func (b *builder) parsed(f *frame, text ast.Expr, bits int, unsigned bool) {
	if text == nil || b.errorsOnly {
		return
	}
	text = ast.Unparen(text)
	if id, ok := text.(*ast.Ident); ok {
		if value := f.assigned[f.info().ObjectOf(id)]; value != nil {
			text = ast.Unparen(value)
		}
	}
	call, ok := text.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return
	}
	// web.Request has PathValue from the http.Request it embeds.
	if fn := callee(f.info(), call); fn == nil || funcKey(fn) != "net/http.Request.PathValue" {
		return
	}
	name, ok := constString(f.info(), call.Args[0])
	if !ok {
		return
	}
	if p := b.params[name]; p != nil {
		p.Schema = integer(bits, unsigned)
	}
}

// bound documents a path parameter that finds a model: its type is the
// type of the column it is matched against.
func (b *builder) bound(f *frame, call *ast.CallExpr, name, column ast.Expr) {
	b.implied(http.StatusNotFound)
	if b.errorsOnly {
		return
	}
	p := b.param(f, name, "model.FromRoute")
	if p == nil {
		return
	}

	model := f.result(call)
	if model == nil || b.g.isUnbound(model) {
		return
	}
	by := cmp.Or(b.route.Fields[p.Name], b.g.routeKey(model))
	if column != nil {
		by, _ = constString(f.info(), column)
	}
	st, ok := model.Underlying().(*types.Struct)
	if !ok {
		return
	}

	for _, field := range b.g.fields(st, response) {
		if columnOf(field) == cmp.Or(by, "id") {
			p.Schema = b.g.schema(field.v.Type(), request, call.Pos())
			break
		}
	}
	if by == "" || by == "id" {
		by = "ID"
	}
	p.Description = fmt.Sprintf("The %s of the %s.", by, strings.ToLower(typeName(model)))
}

// routeKey returns the column that a model's RouteKeyName method names,
// when the method returns a constant.
func (g *generator) routeKey(model types.Type) string {
	obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(model), true, nil, "RouteKeyName")
	fn, ok := obj.(*types.Func)
	if !ok {
		return ""
	}
	decl, ok := g.funcs[fn.Origin()]
	if !ok {
		return ""
	}

	name := ""
	ast.Inspect(decl.decl.Body, func(node ast.Node) bool {
		if ret, ok := node.(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			name, _ = constString(decl.pkg.TypesInfo, ret.Results[0])
		}

		return true
	})

	return name
}

// columnOf returns the database column that a model's field is stored in.
func columnOf(field field) string {
	if name, _, _ := strings.Cut(field.tag.Get("db"), ","); name != "" {
		return name
	}

	return snake(field.v.Name())
}

// respond documents a response that the handler builds.
func (b *builder) respond(f *frame, call *ast.CallExpr, status int, media string, value ast.Expr) {
	answered := cmp.Or(f.statuses[call], f.status, status)
	if b.errorsOnly && answered < 400 {
		f.used[call] = true
		return
	}

	var schema *spec.Schema
	switch {
	case value != nil:
		mark := len(b.g.warnings)
		schema = b.g.valueSchema(f, value)
		if isOpenSchema(schema) && b.declares(answered) {
			// A directive says what the value is, where its type doesn't.
			// The response is still the handler's, with its headers.
			b.g.forget(mark)
			b.outcome(answered, false, b.from(f, call))

			return
		}
	case strings.HasPrefix(media, "text/"):
		schema = &spec.Schema{Type: "string"}
	case media != "":
		schema = &spec.Schema{Type: "string", Format: "binary"}
	}
	b.respondWith(f, call, status, media, schema)
}

// respondWith documents a response of a known schema.
func (b *builder) respondWith(f *frame, call *ast.CallExpr, status int, media string, schema *spec.Schema) {
	if override := cmp.Or(f.statuses[call], f.status); override != 0 {
		status = override
	}
	if b.errorsOnly && status < 400 {
		f.used[call] = true
		return
	}
	if status == http.StatusNoContent || status == http.StatusNotModified {
		media, schema = "", nil
	}

	// The headers are the status's whatever its body is: a 204 has them,
	// and so does a second response with the body of the first.
	out := b.outcome(status, false, b.from(f, call))
	if media == "" {
		return
	}
	encoded, _ := json.Marshal(schema)
	for _, other := range out.content[media] {
		if existing, _ := json.Marshal(other); string(existing) == string(encoded) {
			return
		}
	}
	out.content[media] = append(out.content[media], schema)
}

// fileTypes are the content types of the files a handler is likely to
// name. Go's mime package would know more, and what it knows depends on
// the machine the generator runs on.
var fileTypes = map[string]string{
	".csv": "text/csv", ".txt": "text/plain", ".html": "text/html", ".xml": "application/xml",
	".json": "application/json", ".pdf": "application/pdf", ".zip": "application/zip",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".svg": "image/svg+xml", ".webp": "image/webp", ".ics": "text/calendar",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}

// named returns expr unless it is the empty string, which Download reads
// as "use the path's name".
func (f *frame) named(expr ast.Expr) ast.Expr {
	if expr == nil {
		return nil
	}
	if name, ok := constString(f.info(), expr); ok && name == "" {
		return nil
	}

	return expr
}

// file documents a response that sends a file's bytes. Its content type is
// the one the handler sets, or the type of a constant file name, or else
// application/octet-stream: a stored file is sent as whatever it is, and
// that is the type of bytes nothing more is known of. It isn't */*, which
// says the same and which openapi-python-client can't read: it leaves the
// response out. missing marks a file that is read when the response is
// sent, and answers 404 when it is gone.
func (b *builder) file(f *frame, call *ast.CallExpr, name ast.Expr, missing bool) {
	media := f.media[call]
	if media == "" && name != nil {
		if value, ok := constString(f.info(), name); ok {
			media = fileTypes[strings.ToLower(path.Ext(value))]
		}
	}
	b.respondWith(f, call, http.StatusOK, cmp.Or(media, "application/octet-stream"), &spec.Schema{Type: "string", Format: "binary"})
	if missing {
		b.impliedFrom(b.bare(), http.StatusNotFound)
	}
}

// streamJSON documents web.StreamJSON, which writes its items as an array.
func (b *builder) streamJSON(f *frame, call *ast.CallExpr) {
	items := &spec.Schema{}
	if id := calleeIdent(call); id != nil {
		if instance, ok := f.info().Instances[id]; ok && instance.TypeArgs.Len() == 1 {
			items = b.g.schema(f.resolve(instance.TypeArgs.At(0)), response, call.Pos())
		}
	}
	b.respondWith(f, call, http.StatusOK, "application/json", &spec.Schema{Type: "array", Items: items})
}

// failFrom documents an error that the handler answers with itself, with
// its known headers.
func (b *builder) failFrom(from source, status int, reason ...string) {
	out := b.outcome(status, false, from)
	out.because(status, reason...)
	if status >= 400 {
		out.content["application/json"] = []*spec.Schema{b.g.errorSchema(status)}
	}
}

// implied documents an error that the framework answers with on the
// handler's behalf, such as the 422 of a failed validation.
func (b *builder) implied(status int, reason ...string) {
	b.impliedFrom(b.source(), status, reason...)
}

// impliedFrom is implied for an answer whose headers are known.
func (b *builder) impliedFrom(from source, status int, reason ...string) {
	_, answered := b.status[status]
	out := b.outcome(status, true, from)
	if !answered {
		out.content["application/json"] = []*spec.Schema{b.g.errorSchema(status)}
	}
	out.because(status, reason...)
}

// outcome returns the responses of status for the caller to add to,
// making them the first time. implied says whether the caller is the
// framework answering on the handler's behalf, and from is the answer
// that the caller found. It is the only place a status is made, so that
// every answer is counted: a header is required when each of them has
// it, and one that went uncounted would make it required by accident.
//
// A response the handler builds replaces the implied ones of its status,
// bodies and all, and keeps their reasons and their answers, since
// whatever answered the status before still does. An implied response
// joins what is already there, and never replaces it.
func (b *builder) outcome(status int, implied bool, from source) *outcome {
	out := b.status[status]
	if out == nil || (out.implied && !implied) {
		replaced := out
		out = &outcome{content: map[string][]*spec.Schema{}, implied: implied}
		if replaced != nil {
			// Whatever answered the status before still does.
			out.reasons, out.sources = replaced.reasons, replaced.sources
		}
		b.status[status] = out
	}
	out.sources = append(out.sources, from)

	return out
}

// because records why the status is answered. A cause that doesn't say is
// the usual one for the status.
func (out *outcome) because(status int, reason ...string) {
	if len(reason) == 0 || reason[0] == "" {
		reason = []string{descriptions[status]}
	}
	if reason[0] != "" && !slices.Contains(out.reasons, reason[0]) {
		out.reasons = append(out.reasons, reason[0])
	}
}

// verb matches a formatting verb, with its flags, argument index, width
// and precision.
var verb = regexp.MustCompile(`%[-+# 0]*(?:\[\d+\])?(?:\*|\d+)?(?:\.(?:\*|\d+)?)?(?:\[\d+\])?[a-zA-Z%]`)

// message is the text an error's format sends, with each formatted value
// elided.
func message(format string) string {
	return verb.ReplaceAllStringFunc(format, func(v string) string {
		if v == "%%" {
			return "%"
		}

		return "…"
	})
}

// descriptions are the usual reasons for the statuses that Laravel answers
// with on its own, for a cause that gives none. A status that isn't here
// is described by its HTTP status text.
var descriptions = map[int]string{
	http.StatusBadRequest:          "A required query parameter is missing or invalid.",
	http.StatusUnauthorized:        "The request isn't authenticated.",
	http.StatusForbidden:           "The user isn't allowed to do this.",
	http.StatusNotFound:            "The resource wasn't found.",
	http.StatusUnprocessableEntity: "The request body failed validation.",
	http.StatusTooManyRequests:     "Too many requests.",
}

// finish writes the parameters and responses that the walk found.
func (b *builder) finish(read bool) {
	if b.signed {
		b.signedParameters()
	}
	if b.page != nil {
		b.op.Parameters = append(b.op.Parameters, b.pageParameter())
	}

	statuses := slices.Sorted(func(yield func(int) bool) {
		for status := range b.status {
			if !yield(status) {
				return
			}
		}
	})
	headers := b.headers(statuses)

	succeeds := false
	for _, status := range statuses {
		out := b.status[status]
		succeeds = succeeds || status < 400
		res := &spec.Response{
			Description: cmp.Or(list(out.reasons), descriptions[status], http.StatusText(status), "Response"),
			Headers:     written(headers[status]),
		}
		for _, media := range slices.Sorted(func(yield func(string) bool) {
			for media := range out.content {
				if !yield(media) {
					return
				}
			}
		}) {
			schemas := out.content[media]
			schema := schemas[0]
			if len(schemas) > 1 {
				schema = b.g.alternatives(schemas)
			}
			if res.Content == nil {
				res.Content = spec.NewMap[*spec.MediaType]()
			}
			res.Content.Set(media, &spec.MediaType{Schema: schema})
		}
		b.op.Responses.Set(strconv.Itoa(status), res)
	}

	if !succeeds {
		if read {
			b.g.warn(token.NoPos, "no response could be read from the handler: its successful response is undocumented")
		}
		b.op.Responses.Set("default", &spec.Response{Description: "The response isn't documented."})
	}
}

// pageParameter documents the query parameter that r.Page reads: a cursor
// when the handler answers with a cursor paginator, or else a page number.
func (b *builder) pageParameter() *spec.Parameter {
	cursor := false
	for _, out := range b.status {
		for _, schemas := range out.content {
			for _, schema := range schemas {
				cursor = cursor || strings.HasSuffix(schema.Ref, "CursorPaginator")
			}
		}
	}

	perPage := ""
	if b.page.size > 0 {
		perPage = fmt.Sprintf(" A page holds %d items.", b.page.size)
	}
	if cursor {
		return &spec.Parameter{
			Name:        cmp.Or(b.page.name, "cursor"),
			In:          "query",
			Description: "The cursor of the page to read, from `next_cursor` or `prev_cursor`. Leave it out for the first page." + perPage,
			Schema:      &spec.Schema{Type: "string"},
		}
	}

	return &spec.Parameter{
		Name:        cmp.Or(b.page.name, "page"),
		In:          "query",
		Description: "The number of the page to read." + perPage,
		Schema:      &spec.Schema{Type: "integer", Minimum: new(1.0), Default: 1},
	}
}

// list writes the reasons for a response as a sentence, or a Markdown list
// when there are several.
func list(reasons []string) string {
	if len(reasons) < 2 {
		return strings.Join(reasons, "")
	}

	return "- " + strings.Join(reasons, "\n- ")
}
