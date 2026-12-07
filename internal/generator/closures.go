package generator

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

// closureRole says whether the resolver is looking up a route's handler
// or one of its middleware.
type closureRole int

const (
	roleHandler closureRole = iota
	roleMiddleware
)

// closureReg is a route registration on *routing.Router whose handler
// argument is a function literal, along with its known HTTP methods and
// static path.
type closureReg struct {
	lit     *ast.FuncLit
	methods []string
	path    string
}

func (r closureReg) matches(method, uri string) bool {
	return len(r.methods) > 0 && slices.Contains(r.methods, method) && r.path != "" && pathMatches(uri, r.path)
}

func (r closureReg) contradicts(method, uri string) bool {
	if len(r.methods) > 0 && !slices.Contains(r.methods, method) {
		return true
	}
	if r.path != "" && r.path != "/" && !pathMatches(uri, r.path) {
		return true
	}

	return false
}

// resolvedClosure is a function literal matched to a runtime symbol name,
// together with the function or method declaration that owns it.
type resolvedClosure struct {
	owner *types.Func
	decl  funcDecl
	lit   *ast.FuncLit
}

var (
	// closureStep matches one closure ordinal segment from the Go compiler:
	// "funcN" or bare "N", 1-based, at any nesting depth. A factory inlined
	// into a non-inlined callback (such as routing.Router.Group) drops
	// "func" on the first step too, giving "RequireTeam.1".
	closureStep = regexp.MustCompile(`^(?:func)?([1-9][0-9]*)$`)
	// rangeSegment matches the "-rangeN" suffix the Go compiler gives
	// closures inside a range-over-function loop body.
	rangeSegment = regexp.MustCompile(`-range[0-9]+(?:\.|$)`)
	// wrapSegment matches compiler-generated go/defer wrapper names.
	wrapSegment = regexp.MustCompile(`^(?:go|defer)wrap[0-9]*$`)
	// closureSuffix matches any closure-like numeric segment, including 0,
	// so unresolved closure names keep no operationId.
	closureSuffix = regexp.MustCompile(`^(?:func)?[0-9]+$`)
)

// looksLikeClosure reports whether an unresolved symbol has a closure or
// compiler-wrapper shape. Named lookup always runs before this, so a real
// method named func1 is never seen here.
func looksLikeClosure(symbol string) bool {
	if symbol == "init" || strings.HasPrefix(symbol, "init.") || rangeSegment.MatchString(symbol) {
		return true
	}
	parts := strings.Split(symbol, ".")
	for _, part := range parts[1:] {
		if wrapSegment.MatchString(part) || closureSuffix.MatchString(part) {
			return true
		}
	}

	return false
}

// lookupFunc resolves a named function or method symbol (after type
// arguments and -fm have been stripped) in pkg: F, T.M, or (*T).M.
func lookupFunc(pkg *packages.Package, symbol string) *types.Func {
	if pkg == nil || symbol == "" {
		return nil
	}
	receiver, method, isMethod := strings.Cut(symbol, ".")
	if !isMethod {
		if strings.ContainsAny(symbol, "()*") {
			return nil
		}
		fn, _ := pkg.Types.Scope().Lookup(symbol).(*types.Func)

		return fn
	}
	if method == "" || strings.Contains(method, ".") {
		return nil
	}
	typeName, ok := unwrapReceiver(receiver)
	if !ok {
		return nil
	}
	named, ok := pkg.Types.Scope().Lookup(typeName).(*types.TypeName)
	if !ok {
		return nil
	}
	found, _, _ := types.LookupFieldOrMethod(types.NewPointer(named.Type()), true, pkg.Types, method)
	fn, _ := found.(*types.Func)

	return fn
}

// lookupMiddleware resolves a named middleware symbol (after type
// arguments and -fm have been stripped) in pkg: a function F, a type T or
// (*T) with a Handle method, or a method T.M / (*T).M. site is where the
// middleware's directives are filed.
func lookupMiddleware(pkg *packages.Package, symbol string) (fn *types.Func, site token.Pos) {
	if pkg == nil || symbol == "" {
		return nil, token.NoPos
	}
	receiver, method, isMethod := strings.Cut(symbol, ".")
	if !isMethod {
		if typeName, wrapped := unwrapPointer(receiver); wrapped {
			tn, ok := pkg.Types.Scope().Lookup(typeName).(*types.TypeName)
			if !ok {
				return nil, token.NoPos
			}
			found, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, pkg.Types, "Handle")
			if f, ok := found.(*types.Func); ok {
				return f.Origin(), tn.Pos()
			}

			return nil, token.NoPos
		}
		if strings.ContainsAny(receiver, "()*") {
			return nil, token.NoPos
		}
		switch obj := pkg.Types.Scope().Lookup(receiver).(type) {
		case *types.Func:
			return obj.Origin(), obj.Pos()
		case *types.TypeName:
			found, _, _ := types.LookupFieldOrMethod(types.NewPointer(obj.Type()), true, pkg.Types, "Handle")
			if f, ok := found.(*types.Func); ok {
				return f.Origin(), obj.Pos()
			}
		}

		return nil, token.NoPos
	}
	if method == "" || strings.Contains(method, ".") {
		return nil, token.NoPos
	}
	typeName, ok := unwrapReceiver(receiver)
	if !ok {
		return nil, token.NoPos
	}
	tn, ok := pkg.Types.Scope().Lookup(typeName).(*types.TypeName)
	if !ok {
		return nil, token.NoPos
	}
	found, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, pkg.Types, method)
	if f, ok := found.(*types.Func); ok {
		return f.Origin(), tn.Pos()
	}

	return nil, token.NoPos
}

// unwrapPointer extracts T from "(*T)" and reports whether receiver had
// that form.
func unwrapPointer(receiver string) (string, bool) {
	if strings.HasPrefix(receiver, "(*") && strings.HasSuffix(receiver, ")") {
		name := receiver[2 : len(receiver)-1]
		if name != "" && !strings.ContainsAny(name, "()*") {
			return name, true
		}
	}

	return "", false
}

// unwrapReceiver extracts T from "T" or "(*T)".
func unwrapReceiver(receiver string) (string, bool) {
	if name, ok := unwrapPointer(receiver); ok {
		return name, true
	}
	if receiver != "" && !strings.ContainsAny(receiver, "()*") {
		return receiver, true
	}

	return "", false
}

// ownerNear finds the declaring function's position for a refused closure
// prefix, peeling trailing segments until a function or method is found.
func ownerNear(pkg *packages.Package, prefix string) token.Pos {
	if prefix == "" {
		return token.NoPos
	}
	parts := strings.Split(prefix, ".")
	for i := len(parts); i >= 1; i-- {
		if fn := lookupFunc(pkg, strings.Join(parts[:i], ".")); fn != nil {
			return fn.Pos()
		}
	}

	return token.NoPos
}

// resolveClosure resolves a runtime closure symbol in pkg to its unique
// *ast.FuncLit, or returns why it was refused and the owner's position
// when known. isClosure is false only when symbol does not look like a
// closure at all (an ordinary missing function or method).
func (g *generator) resolveClosure(pkg *packages.Package, symbol string, role closureRole, method, uri string) (res *resolvedClosure, near token.Pos, why string, isClosure bool) {
	if g.closuresOff {
		if looksLikeClosure(symbol) || ownerNear(pkg, symbol).IsValid() {
			return nil, token.NoPos, "", true
		}

		return nil, token.NoPos, "", false
	}

	if symbol == "init" || strings.HasPrefix(symbol, "init.") {
		if strings.HasPrefix(symbol, "init.func") {
			return nil, token.NoPos, "it is a closure in a package-level variable, whose number shifts across files", true
		}

		return nil, token.NoPos, "it is a closure in an init function, whose number shifts across files", true
	}

	if loc := rangeSegment.FindStringIndex(symbol); loc != nil {
		return nil, ownerNear(pkg, symbol[:loc[0]]), "it is a closure inside a range-over-function loop", true
	}

	parts := strings.Split(symbol, ".")
	for i := 1; i < len(parts); i++ {
		if wrapSegment.MatchString(parts[i]) {
			kind := strings.TrimRight(parts[i], "0123456789")

			return nil, ownerNear(pkg, strings.Join(parts[:i], ".")), fmt.Sprintf("it is a compiler-generated %s wrapper", kind), true
		}
	}

	// Peel closure steps right to left until the remaining prefix resolves
	// to a declared function or method in pkg.
	var owner *types.Func
	var steps []int
	for i := len(parts) - 1; i >= 1; i-- {
		m := closureStep.FindStringSubmatch(parts[i])
		if m == nil {
			break
		}
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 1 {
			break
		}
		steps = append(steps, n)
		if fn := lookupFunc(pkg, strings.Join(parts[:i], ".")); fn != nil {
			owner = fn
			break
		}
	}
	slices.Reverse(steps)

	if owner == nil {
		// Check whether a shorter prefix names a declared function or
		// method, meaning the tail itself didn't parse.
		for k := min(2, len(parts)-1); k >= 1; k-- {
			if fn := lookupFunc(pkg, strings.Join(parts[:k], ".")); fn != nil {
				return nil, fn.Pos(), "its closure name doesn't match the expected format", true
			}
		}

		return nil, token.NoPos, "", looksLikeClosure(symbol)
	}

	ownerDecl, ok := g.funcs[owner.Origin()]
	if !ok || ownerDecl.decl.Body == nil {
		return nil, owner.Pos(), "its declaring function has no body", true
	}

	bodies := []*ast.BlockStmt{ownerDecl.decl.Body}
	var candidates []*ast.FuncLit
	for _, step := range steps {
		var next []*ast.FuncLit
		for _, body := range bodies {
			next = append(next, candidateLiterals(ownerDecl.pkg.TypesInfo, body, step)...)
		}
		if len(next) == 0 {
			return nil, owner.Pos(), "it doesn't match any closure in the source", true
		}
		candidates = next
		bodies = make([]*ast.BlockStmt, len(next))
		for i, lit := range next {
			bodies[i] = lit.Body
		}
	}

	// Narrow the final step by exact go/types signature.
	var typed []*ast.FuncLit
	for _, lit := range candidates {
		sig, _ := ownerDecl.pkg.TypesInfo.TypeOf(lit).(*types.Signature)
		handles, guards := handlerShape(sig)
		if (role == roleHandler && handles) || (role == roleMiddleware && guards) {
			typed = append(typed, lit)
		}
	}
	if len(typed) == 0 {
		if role == roleHandler {
			return nil, owner.Pos(), "the matching closure doesn't have a handler's signature", true
		}

		return nil, owner.Pos(), "the matching closure doesn't have a middleware's signature", true
	}

	survivors := typed
	if role == roleHandler {
		regs := g.closureRegs[owner.Origin()]
		var matched []*ast.FuncLit
		for _, reg := range regs {
			if reg.matches(method, uri) && !slices.Contains(matched, reg.lit) {
				matched = append(matched, reg.lit)
			}
		}
		if len(matched) > 0 {
			var narrowed []*ast.FuncLit
			for _, lit := range survivors {
				if slices.Contains(matched, lit) {
					narrowed = append(narrowed, lit)
				}
			}
			if len(narrowed) == 0 {
				return nil, owner.Pos(), "it doesn't match the route's registration in the source", true
			}
			survivors = narrowed
		} else if len(regs) > 0 {
			var narrowed []*ast.FuncLit
			for _, lit := range survivors {
				if !contradictsRoute(regs, lit, method, uri) {
					narrowed = append(narrowed, lit)
				}
			}
			if len(narrowed) == 0 {
				return nil, owner.Pos(), "it doesn't match the route's registration in the source", true
			}
			survivors = narrowed
		}
	}

	if len(survivors) > 1 {
		return nil, owner.Pos(), "dead code or a constant condition before it makes its number uncertain", true
	}

	lit := survivors[0]
	if role == roleHandler && isHandlerDecorator(ownerDecl.pkg.TypesInfo, owner, lit) {
		return nil, owner.Pos(), "several routes can share one closure returned by a function that takes a handler", true
	}

	return &resolvedClosure{owner: owner, decl: ownerDecl, lit: lit}, owner.Pos(), "", true
}

func contradictsRoute(regs []closureReg, lit *ast.FuncLit, method, uri string) bool {
	seen := false
	for _, reg := range regs {
		if reg.lit != lit {
			continue
		}
		seen = true
		if !reg.contradicts(method, uri) {
			return false
		}
	}

	return seen
}

type litInfo struct {
	lit      *ast.FuncLit
	doubtful bool
}

// candidateLiterals returns the direct-child *ast.FuncLits of body whose
// 1-based ordinal could equal step given which preceding literals are
// doubtful (under a constant condition or after dead-code terminators).
// Literal i (1-based) is a candidate when certainBefore(i)+1 <= step <= i.
func candidateLiterals(info *types.Info, body *ast.BlockStmt, step int) []*ast.FuncLit {
	if body == nil || step < 1 {
		return nil
	}
	lits := collectLiterals(info, body)
	var out []*ast.FuncLit
	certainBefore := 0
	for idx, item := range lits {
		i := idx + 1
		if certainBefore+1 <= step && step <= i {
			out = append(out, item.lit)
		}
		if !item.doubtful {
			certainBefore++
		}
	}

	return out
}

// collectLiterals lists the direct-child *ast.FuncLits of body in source
// order, skipping range-over-function bodies and marking literals under
// constant if/switch/for conditions or after return/goto/break/continue/
// panic in their block as doubtful.
func collectLiterals(info *types.Info, body *ast.BlockStmt) []litInfo {
	var lits []litInfo
	var walkNode func(node ast.Node, doubtful bool)
	walkStmts := func(stmts []ast.Stmt, doubtful bool) {
		terminated := false
		for _, s := range stmts {
			if _, labeled := s.(*ast.LabeledStmt); labeled {
				// A label is a jump target in valid Go, so statements
				// from the label on can run again.
				terminated = false
			}
			walkNode(s, doubtful || terminated)
			if terminatesBlock(info, s) {
				terminated = true
			}
		}
	}

	walkNode = func(node ast.Node, doubtful bool) {
		if node == nil {
			return
		}
		ast.Inspect(node, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			switch n := n.(type) {
			case *ast.FuncLit:
				lits = append(lits, litInfo{lit: n, doubtful: doubtful})
				return false
			case *ast.BlockStmt:
				walkStmts(n.List, doubtful)
				return false
			case *ast.IfStmt:
				walkNode(n.Init, doubtful)
				d := doubtful || hasConstCond(info, n.Cond)
				walkNode(n.Cond, d)
				walkNode(n.Body, d)
				walkNode(n.Else, d)
				return false
			case *ast.SwitchStmt:
				walkNode(n.Init, doubtful)
				walkNode(n.Tag, doubtful)
				d := doubtful || hasConstSwitch(info, n)
				walkNode(n.Body, d)
				return false
			case *ast.ForStmt:
				walkNode(n.Init, doubtful)
				d := doubtful || (n.Cond != nil && hasConstCond(info, n.Cond))
				walkNode(n.Cond, d)
				walkNode(n.Post, d)
				walkNode(n.Body, d)
				return false
			case *ast.RangeStmt:
				walkNode(n.Key, doubtful)
				walkNode(n.Value, doubtful)
				walkNode(n.X, doubtful)
				if !isRangeOverFunc(info, n) {
					walkNode(n.Body, doubtful)
				}
				return false
			case *ast.CaseClause:
				for _, e := range n.List {
					walkNode(e, doubtful)
				}
				walkStmts(n.Body, doubtful)
				return false
			case *ast.CommClause:
				walkNode(n.Comm, doubtful)
				walkStmts(n.Body, doubtful)
				return false
			}

			return true
		})
	}

	walkNode(body, false)

	return lits
}

// isRangeOverFunc reports whether s ranges over a function value (an
// iterator), whose body becomes a separate -rangeN function and takes no
// closure ordinal at the enclosing level.
func isRangeOverFunc(info *types.Info, s *ast.RangeStmt) bool {
	if s.X == nil {
		return false
	}
	t := info.TypeOf(s.X)
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Signature)

	return ok
}

// hasConstCond reports whether expr has a constant value in info or
// folds statically to a boolean via short-circuit && / || (which the Go
// compiler prunes inside if and for conditions).
func hasConstCond(info *types.Info, expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if info.Types[expr].Value != nil {
		return true
	}
	_, ok := staticBool(info, expr)

	return ok
}

// staticBool evaluates boolean expressions whose result is fixed at
// compile time, including short-circuiting "false && x" and "true || x".
func staticBool(info *types.Info, expr ast.Expr) (bool, bool) {
	if expr == nil {
		return false, false
	}
	expr = ast.Unparen(expr)
	if v := info.Types[expr].Value; v != nil && v.Kind() == constant.Bool {
		return constant.BoolVal(v), true
	}
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			if v, ok := staticBool(info, e.X); ok {
				return !v, true
			}
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND:
			if lv, ok := staticBool(info, e.X); ok {
				if !lv {
					return false, true
				}
				return staticBool(info, e.Y)
			}
		case token.LOR:
			if lv, ok := staticBool(info, e.X); ok {
				if lv {
					return true, true
				}
				return staticBool(info, e.Y)
			}
		}
	}

	return false, false
}

// hasConstSwitch reports whether a switch statement has a constant tag or,
// when tagless, any case expression with a statically constant value.
func hasConstSwitch(info *types.Info, s *ast.SwitchStmt) bool {
	if s.Tag != nil {
		return info.Types[s.Tag].Value != nil
	}
	if s.Body == nil {
		return false
	}
	for _, stmt := range s.Body.List {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, expr := range clause.List {
			if hasConstCond(info, expr) {
				return true
			}
		}
	}

	return false
}

// terminatesBlock reports whether s is a return, goto, break, continue,
// or built-in panic statement, after which subsequent statements in the
// same block are dead.
func terminatesBlock(info *types.Info, s ast.Stmt) bool {
	for {
		labeled, ok := s.(*ast.LabeledStmt)
		if !ok {
			break
		}
		s = labeled.Stmt
	}
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok == token.GOTO || s.Tok == token.BREAK || s.Tok == token.CONTINUE
	case *ast.ExprStmt:
		call, ok := ast.Unparen(s.X).(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := ast.Unparen(call.Fun).(*ast.Ident)
		if !ok {
			return false
		}
		builtin, ok := info.Uses[id].(*types.Builtin)

		return ok && builtin.Name() == "panic"
	}

	return false
}

// isHandlerType reports whether t is a handler function type, such as
// web.Handler or func(*web.Request) *web.Response.
func isHandlerType(t types.Type) bool {
	if t == nil {
		return false
	}
	sig, ok := t.Underlying().(*types.Signature)
	if !ok {
		return false
	}
	handles, _ := handlerShape(sig)

	return handles
}

// isMiddlewareType reports whether t is a middleware type: web.Middleware,
// web.MiddlewareFunc, or a function type with a middleware's signature.
func isMiddlewareType(t types.Type) bool {
	if t == nil {
		return false
	}
	if isExactNamed(t, webPkg, "Middleware") || isExactNamed(t, webPkg, "MiddlewareFunc") {
		return true
	}
	sig, ok := t.Underlying().(*types.Signature)
	if !ok {
		return false
	}
	_, guards := handlerShape(sig)

	return guards
}

func returnsHandler(sig *types.Signature) bool {
	return sig != nil && sig.Results().Len() == 1 && isHandlerType(sig.Results().At(0).Type())
}

func returnsMiddleware(sig *types.Signature) bool {
	return sig != nil && sig.Results().Len() == 1 && isMiddlewareType(sig.Results().At(0).Type())
}

// hasClosureOfShape reports whether body contains a function literal with
// the requested handler or middleware signature.
func hasClosureOfShape(info *types.Info, body *ast.BlockStmt, role closureRole) bool {
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		lit, ok := n.(*ast.FuncLit)
		if !ok {
			return true
		}
		if sig, ok := info.TypeOf(lit).(*types.Signature); ok {
			handles, guards := handlerShape(sig)
			if (role == roleHandler && handles) || (role == roleMiddleware && guards) {
				found = true
				return false
			}
		}

		return true
	})

	return found
}

// isHandlerDecorator reports whether owner takes a handler parameter and
// wraps it in lit, so multiple routes share one closure name while hiding
// the wrapped handler.
func isHandlerDecorator(info *types.Info, owner *types.Func, lit *ast.FuncLit) bool {
	sig := owner.Signature()
	var handlerParams []*types.Var
	for i := range sig.Params().Len() {
		param := sig.Params().At(i)
		t := param.Type()
		if sig.Variadic() && i == sig.Params().Len()-1 {
			if slice, ok := types.Unalias(t).(*types.Slice); ok {
				t = slice.Elem()
			}
		}
		if isHandlerType(t) {
			handlerParams = append(handlerParams, param)
		}
	}
	if len(handlerParams) == 0 {
		return false
	}
	if returnsHandler(sig) {
		return true
	}
	used := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if used {
			return false
		}
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := info.Uses[id].(*types.Var); ok && slices.Contains(handlerParams, v) {
				used = true
				return false
			}
		}

		return true
	})

	return used
}

// ownerName formats fn as "pkg.Func" or "pkg.Type.Method" for diagnostics.
func ownerName(pkg *packages.Package, fn *types.Func) string {
	name := fn.Name()
	if recv := fn.Signature().Recv(); recv != nil {
		t := types.Unalias(recv.Type())
		if ptr, ok := t.(*types.Pointer); ok {
			t = types.Unalias(ptr.Elem())
		}
		if named, ok := t.(*types.Named); ok {
			name = named.Obj().Name() + "." + name
		}
	}

	return pkg.Name + "." + name
}

// closureCanary verifies at the start of each run that the active Go
// toolchain names closures in the shapes this package models. Swapped in
// tests to simulate a future Go release that changes closure names.
var closureCanary = checkClosureCanary

func runtimeFuncName(fn any) string {
	f := runtime.FuncForPC(reflect.ValueOf(fn).Pointer())
	if f == nil {
		return ""
	}

	return f.Name()
}

// checkClosureCanary compares the runtime names of five modelled closure
// shapes against what the resolver expects. Either spelling of a nested
// step is accepted because -gcflags='-N -l' changes inlining.
func checkClosureCanary() bool {
	prefix, _, ok := strings.Cut(runtimeFuncName(canaryProbes), ".canaryProbes")
	if !ok {
		return false
	}
	pair1, pair2, afterDead, nested, directFactory, nestedFactory := canaryProbes()
	checks := []struct {
		got  string
		want []string
	}{
		{runtimeFuncName(pair1), []string{"canaryProbes.func1"}},
		{runtimeFuncName(pair2), []string{"canaryProbes.func2"}},
		{runtimeFuncName(afterDead), []string{"canaryDead.func1"}},
		{runtimeFuncName(nested), []string{"canaryNested.func1.1", "canaryNested.func1.func1"}},
		{runtimeFuncName(directFactory), []string{"canaryFactory.func1"}},
		{runtimeFuncName(nestedFactory), []string{"canaryFactory.1", "canaryFactory.func1"}},
	}
	for _, c := range checks {
		suffix, ok := strings.CutPrefix(c.got, prefix+".")
		if !ok || !slices.Contains(c.want, suffix) {
			return false
		}
	}

	return true
}

//go:noinline
func canaryInvoke(fn func() func()) func() { return fn() }

func canaryFactory() func() {
	return func() {}
}

func canaryDead() func() {
	if false {
		_ = func() {}
	}

	return func() {}
}

func canaryNested() func() {
	return canaryInvoke(func() func() {
		return func() {}
	})
}

func canaryProbes() (pair1, pair2, afterDead, nested, directFactory, nestedFactory func()) {
	pair1 = func() {}
	pair2 = func() {}
	afterDead = canaryDead()
	nested = canaryNested()
	directFactory = canaryFactory()
	nestedFactory = canaryInvoke(func() func() {
		return canaryFactory()
	})

	return pair1, pair2, afterDead, nested, directFactory, nestedFactory
}
