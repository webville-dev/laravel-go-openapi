// Package generator builds an OpenAPI document from a Laravel application's
// route table and the Go source of its handlers.
//
// The route table says which paths exist, which function handles each, and
// which middleware runs. Everything else is read from the source with
// go/packages: a handler's calls on the request (Validate, Query, PathInt)
// give the parameters and the body, the forms' Rules methods give the
// constraints, and the responses it builds give the response schemas.
package generator

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"go.laravel.com/web"
	"golang.org/x/tools/go/packages"

	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// Config says what to document and how. It is the part of the package's
// Options that decides what the document says, with the Options' defaults
// already applied: the generator sets none of its own, so Title, Version,
// and SessionCookie are written as they are given.
type Config struct {
	// Dir is the application's root, where its go.mod is. Its packages are
	// loaded as ./... from there. Empty is the current directory.
	Dir string

	// Title, Version, and Description are the document's info. An empty
	// Description is left out.
	Title       string
	Version     string
	Description string
	// Servers are the base URLs the API answers at.
	Servers []string

	// Include reports whether a route is documented. Nil documents the
	// routes of the API group that the application's own functions handle.
	Include func(web.Route) bool

	// ExactLengths writes a string's Min and Max as minLength and maxLength,
	// for an application that removed the TrimStrings middleware. Without
	// it, a limit is written so that it measures the trimmed text, as
	// Laravel does.
	ExactLengths bool

	// SessionCookie names the session cookie in the security scheme of
	// routes behind auth.Authenticate alone.
	SessionCookie string

	// RequireSummaries warns about each handler whose operations have no
	// summary, so that --strict fails until every handler has a doc comment
	// or a //openapi:summary.
	RequireSummaries bool

	// Tags come first in the document, in this order, and the rest follow
	// by name. A description replaces the one from the packages' doc
	// comments.
	Tags []Tag
}

// A Tag names a group of operations and describes it. It mirrors the
// package's own Tag, which this package can't import.
type Tag struct {
	// Name is the group's name, as the operations' tags spell it.
	Name string
	// Description replaces the one from the packages' doc comments. Empty
	// keeps it.
	Description string
}

// A Warning is something the generator couldn't read from the source, so
// the document says less than the application does.
type Warning struct {
	// Route is the method and path, such as "POST /api/posts".
	Route string
	// Pos is the file and line, relative to the application's root.
	Pos string
	// Message says what couldn't be read and what the document has instead.
	Message string
	// Advisory marks a warning about a choice the generator made, such as
	// the name of a component whose own name was taken. The document says
	// all the code does, so --strict lets it pass.
	Advisory bool
}

// String returns the warning on one line, as "pos: route: message". The
// route is left out of a warning that no route owns, such as a problem
// with a directive, and a warning with no position has "-" in its place,
// so that the line still splits at its first colon.
func (w Warning) String() string {
	if w.Route == "" {
		return fmt.Sprintf("%s: %s", cmp.Or(w.Pos, "-"), w.Message)
	}

	return fmt.Sprintf("%s: %s: %s", cmp.Or(w.Pos, "-"), w.Route, w.Message)
}

// Result is a generated document and what it leaves out.
type Result struct {
	// Document is never nil. Its paths are in the order of the routes and
	// its components are sorted by name.
	Document *spec.Document
	// Warnings are the routes' warnings, in the order of the routes, and
	// then the problems with directives, in the order of the source. Each
	// is there once. The advisory ones are among them: the caller sorts
	// them out by [Warning.Advisory].
	Warnings []Warning
	Coverage Coverage
}

// Coverage says how much of the API its authors have described.
type Coverage struct {
	// Operations is how many operations the document has.
	Operations int
	// Summarized is how many of them have a summary.
	Summarized int
	// Undocumented are the handlers without a summary, each once, with the
	// operations they handle: one doc comment documents them all.
	Undocumented []Undocumented
}

// Undocumented is a handler whose operations have no summary.
type Undocumented struct {
	// Pos is the handler's file and line, relative to the application's
	// root. It is empty for a handler whose source couldn't be read.
	Pos string
	// Handler names the handler, such as "posts.Index".
	Handler string
	// Routes are the operations it handles, such as "GET /api/posts".
	Routes []string
}

// String returns the handler on one line, as "pos: handler (routes)", with
// "-" for a handler that has no position.
func (u Undocumented) String() string {
	return fmt.Sprintf("%s: %s (%s)", cmp.Or(u.Pos, "-"), u.Handler, strings.Join(u.Routes, ", "))
}

// generator holds the state of one [Generate] call: the source it loaded,
// indexed by what the walk looks up; the components built so far; and the
// warnings. Generate makes one and discards it, so nothing is carried from
// one call to the next, and it is used by one goroutine.
//
// The indexes are filled once, by load, before any route is read. The
// rest grows as the routes are documented, in their order, which is why a
// component's name and a warning's place can depend on that order and on
// nothing else.
type generator struct {
	cfg Config
	// fset holds the positions of everything loaded, which warnings turn
	// into a file and line.
	fset *token.FileSet

	// pkgs are the packages read from source, by import path.
	pkgs map[string]*packages.Package
	// funcs are the declarations of the functions and methods in pkgs.
	funcs map[*types.Func]funcDecl
	// docs are the doc comments of fields, types, and constants, by the
	// position of the name they document.
	docs map[token.Pos]string
	// instances are the lists of type arguments that the source uses each
	// generic function, and each method of a generic type, with as a
	// value, in the order they are first written. registrations are the
	// route registrations on *routing.Router that name one with a constant
	// path, keyed by its origin function. unbound are the type parameters
	// of the operation being built when its route couldn't be settled to
	// one list of type arguments, and so are documented by their
	// constraints.
	instances     map[*types.Func][][]types.Type
	registrations map[*types.Func][]registration
	closureRegs   map[*types.Func][]closureReg
	unbound       map[*types.TypeParam]bool
	usedUnbound   bool
	// closuresOff is set when the canary finds that this Go release
	// names closures differently, and closuresWarned once that has been
	// reported, at the first closure the routes have.
	closuresOff    bool
	closuresWarned bool
	// vars are the package-level variables with an initial value, and
	// changed are the ones that the application assigns to later.
	vars    map[*types.Var]varDecl
	changed map[*types.Var]bool

	// schemas are the document's component schemas, by name. They are
	// sorted once every route is read.
	schemas *spec.Map[*spec.Schema]
	// names maps a type in a mode to its component's name, and taken maps
	// the other way.
	names map[string]string
	taken map[string]string
	// heldForms are the bodies that functions hold to the rules they pass,
	// by the type and the function, named once every route is read.
	heldForms map[string]*heldBody
	// expanding are the named types whose schemas are being built, from
	// the one that was asked for to the one the walk is in, and shapes is
	// how many lists, maps, and structs the walk is inside. cuts counts
	// the places where a type came round to itself with no shape between,
	// and was left open. See generator.named.
	expanding []*expansion
	shapes    int
	cuts      int
	// rules caches what each type's Rules method says, read on first use.
	rules map[*types.TypeName]*typeRules
	// directives are the //openapi: comments, by the position of the name
	// they document, as docs is. packageDirectives are those of package
	// clauses, under token.NoPos.
	directives        map[token.Pos][]*directive
	packageDirectives map[*packages.Package]map[token.Pos][]*directive
	// diagnostics are the problems with directives, which no route owns.
	diagnostics []diagnostic
	// coverage counts the operations and their summaries as they are
	// built.
	coverage Coverage
	// reading is the Rules method whose rules are being read.
	reading *reading

	// security are the security schemes that the routes' middleware asks
	// for, by name. Only the ones some operation uses are there.
	security *spec.Map[*spec.SecurityScheme]
	// tags are the descriptions of the operations' groups, from the first
	// package whose doc comment describes each. describedBy lists all of
	// those packages, so that a group two packages describe is a warning.
	tags        map[string]string
	describedBy map[string][]string

	// route is the operation being built, which warnings name. It is ""
	// outside the loop over the routes.
	route string
	// warnings are the routes' warnings, in the order they were found.
	// warned holds every warning and diagnostic reported, so that each is
	// reported once.
	warnings []Warning
	warned   map[Warning]bool
}

// registration is a route registration on a *routing.Router whose handler
// names a generic function or a method of a generic type with concrete
// type arguments, along with its HTTP methods and static path.
type registration struct {
	args    []types.Type
	methods []string
	path    string
}

// funcDecl is the declaration of a function or method, with the package it
// is in: a body's expressions are typed by its own package's information,
// and the walk follows calls from one package into another.
type funcDecl struct {
	decl *ast.FuncDecl
	pkg  *packages.Package
}

// funcBody is a function or function literal whose body the walk reads,
// with the package that holds its type information. decl is nil for a
// function literal.
type funcBody struct {
	pkg  *packages.Package
	decl *ast.FuncDecl
	typ  *ast.FuncType
	body *ast.BlockStmt
}

func (d funcDecl) body() funcBody {
	return funcBody{pkg: d.pkg, decl: d.decl, typ: d.decl.Type, body: d.decl.Body}
}

// Generate documents routes, reading the handlers from the source in
// cfg.Dir. The routes that cfg.Include refuses are left out, and so are a
// handler hidden with //openapi:hide, a HEAD method, and a route that
// answers every method. routes itself isn't changed.
//
// What can't be read from the source is a [Warning] in the Result, never
// an error: the document says less, and says nothing wrong. Generate
// returns an error, and no Result, only when the source in cfg.Dir can't
// be loaded or doesn't compile. The error says which: that cfg.Dir isn't
// there, when it wraps [io/fs.ErrNotExist], or isn't in a module, that
// there is no go command, when it wraps [exec.ErrNotFound], or what the
// compiler's problems are, each once. A handler whose package has no source at
// all, such as one a test registers, costs a warning for its own routes.
//
// A panic in the generator's own reading is a bug in this package, and
// Generate returns it as an error too, with the route it was reading and
// the stack, rather than let it end the caller's process. The whole run is
// given up: the components are half built by then, so a document of the
// other routes could say something wrong. A panic in cfg.Include is the
// caller's own and isn't caught: Include is called before anything is
// read.
//
// The Result depends on cfg, the routes, and the source alone, so the
// same three always give the same document and the same warnings.
func Generate(cfg Config, routes []web.Route) (result *Result, err error) {
	include := cfg.Include
	if include == nil {
		include = IsAPIRoute
	}
	// Include is the caller's code, so it runs before the recover below is
	// deferred.
	routes = slices.DeleteFunc(slices.Clone(routes), func(route web.Route) bool { return !include(route) })

	g := &generator{
		cfg:           cfg,
		fset:          token.NewFileSet(),
		pkgs:          map[string]*packages.Package{},
		funcs:         map[*types.Func]funcDecl{},
		instances:     map[*types.Func][][]types.Type{},
		registrations: map[*types.Func][]registration{},
		closureRegs:   map[*types.Func][]closureReg{},
		docs:          map[token.Pos]string{},
		vars:          map[*types.Var]varDecl{},
		changed:       map[*types.Var]bool{},
		schemas:       spec.NewMap[*spec.Schema](),
		names:         map[string]string{},
		taken:         map[string]string{},
		heldForms:     map[string]*heldBody{},
		rules:         map[*types.TypeName]*typeRules{},

		directives:        map[token.Pos][]*directive{},
		packageDirectives: map[*packages.Package]map[token.Pos][]*directive{},
		security:          spec.NewMap[*spec.SecurityScheme](),
		tags:              map[string]string{},
		describedBy:       map[string][]string{},
		warned:            map[Warning]bool{},
	}
	defer func() {
		if cause := recover(); cause != nil {
			result, err = nil, g.bug(cause, debug.Stack())
		}
	}()
	g.closuresOff = !closureCanary()
	if err := g.load(routes); err != nil {
		return nil, err
	}
	g.checkHandlers()
	g.checkDirectives()

	doc := &spec.Document{
		OpenAPI: "3.1.0",
		Info: spec.Info{
			Title:       cfg.Title,
			Description: cfg.Description,
			Version:     cfg.Version,
		},
		Paths: spec.NewMap[*spec.PathItem](),
	}
	for _, server := range cfg.Servers {
		doc.Servers = append(doc.Servers, spec.Server{URL: server})
	}

	var identified []operationOf
	for _, route := range routes {
		methods := slices.DeleteFunc(slices.Clone(route.Methods), func(method string) bool { return method == http.MethodHead })
		path, params := openAPIPath(route.URI)
		if len(methods) == 0 {
			g.route = "ANY " + route.URI
			g.warn(token.NoPos, "the route answers every method, which OpenAPI can't say: it is left out. Register it for the methods it handles")
			continue
		}

		for _, method := range methods {
			g.route = method + " " + route.URI
			op := g.operation(route, method, params)
			if op == nil {
				// The handler is hidden.
				continue
			}
			if op.OperationID != "" {
				identified = append(identified, operationOf{op: op, route: g.route, method: method, named: route.Name != ""})
			}

			item, ok := doc.Paths.Get(path)
			if !ok {
				item = &spec.PathItem{}
				doc.Paths.Set(path, item)
			}
			if !item.Set(method, op) {
				g.warn(token.NoPos, fmt.Sprintf("OpenAPI has no %s operation: it is left out", method))
			}
		}
	}

	g.nameHeld()
	g.identify(identified)
	g.route = ""
	doc.Tags = g.tagList()

	g.schemas.Sort()
	g.security.Sort()
	if g.schemas.Len() > 0 || g.security.Len() > 0 {
		doc.Components = &spec.Components{}
		if g.schemas.Len() > 0 {
			doc.Components.Schemas = g.schemas
		}
		if g.security.Len() > 0 {
			doc.Components.SecuritySchemes = g.security
		}
	}

	// The problems with directives follow the routes' warnings, in the
	// order of the source.
	slices.SortStableFunc(g.diagnostics, func(a, b diagnostic) int {
		pa, pb := g.fset.Position(a.pos), g.fset.Position(b.pos)

		return cmp.Or(cmp.Compare(pa.Filename, pb.Filename), cmp.Compare(pa.Offset, pb.Offset))
	})
	for _, one := range g.diagnostics {
		g.warnings = append(g.warnings, one.warning)
	}

	return &Result{Document: doc, Warnings: g.warnings, Coverage: g.coverage}, nil
}

// bug returns the error for a panic in the generator, with the value it
// panicked with and the stack of the goroutine, which is the one that
// panicked. It names the route being read, when there is one, since the
// stack says where the generator failed and not which of the
// application's handlers it failed on.
func (g *generator) bug(cause any, stack []byte) error {
	reading := "the application's source"
	if g.route != "" {
		reading = g.route
	}

	return fmt.Errorf("openapi: the generator panicked while it read %s, which is a bug in laravel-go-openapi: report it with this stack: %v\n%s",
		reading, cause, bytes.TrimRight(stack, "\n"))
}

// operationOf is an operation with the route and method it answers.
type operationOf struct {
	// op is the operation, whose OperationID identify may change.
	op *spec.Operation
	// route is the method and path, as warnings name it.
	route, method string
	// named marks an operation whose ID is its route's name.
	named bool
}

// identify makes every operation's ID its own. An ID is the route's name,
// or else the handler's, and the method is added to the second of two that
// are the same: a route that answers PUT and PATCH is tickets.update and
// tickets.update.patch. The routes' names are given out first, so that no
// handler's ID takes a name that a route was given. An ID that is taken
// even with its method is numbered and reported, with the route that has
// it.
func (g *generator) identify(operations []operationOf) {
	holders := map[string]string{}
	for _, named := range []bool{true, false} {
		for _, one := range operations {
			if one.named != named {
				continue
			}

			id := one.op.OperationID
			if _, taken := holders[id]; taken {
				id += "." + strings.ToLower(one.method)
			}
			if holder, taken := holders[id]; taken {
				wanted := id
				for n := 2; taken; n++ {
					id = fmt.Sprintf("%s.%d", wanted, n)
					_, taken = holders[id]
				}
				g.route = one.route
				g.warn(token.NoPos, fmt.Sprintf(
					"the operation ID %s is %s's, so this one is %s, and which is which depends on the routes' order: give one of the routes a name of its own with Name",
					wanted, holder, id,
				))
			}
			holders[id] = one.route
			one.op.OperationID = id
		}
	}
}

// forget drops the warnings from mark on, for a value that a directive
// describes in place of what the generator read.
func (g *generator) forget(mark int) {
	for _, w := range g.warnings[mark:] {
		delete(g.warned, w)
	}
	g.warnings = g.warnings[:mark]
}

// IsAPIRoute reports whether route is one of the application's own in the
// API group: its errors are always JSON, and neither Laravel nor a
// standard http.Handler answers it.
func IsAPIRoute(route web.Route) bool {
	return route.JSON && !route.Standard && !strings.Contains(route.URI, "...}") &&
		!strings.HasPrefix(route.Handler, "go.laravel.com") && strings.Contains(route.Handler, ".")
}

// load reads the application's packages, and those of the handlers outside
// it, from source. Their dependencies come from the build cache's export
// data, which is why loading takes about a second rather than ten.
func (g *generator) load(routes []web.Route) error {
	patterns := []string{"./..."}
	for _, route := range routes {
		if pkg, _ := splitHandler(route.Handler); pkg != "" && !slices.Contains(patterns, pkg) {
			patterns = append(patterns, pkg)
		}
		// The application's own middleware is read as its handlers are.
		for _, name := range route.Middleware {
			if strings.HasPrefix(name, "go.laravel.com") {
				continue
			}
			if pkg, _ := splitHandler(middlewareName(name)); pkg != "" && !slices.Contains(patterns, pkg) {
				patterns = append(patterns, pkg)
			}
		}
	}

	// The go command reports a root that isn't there as its own binary
	// missing, so the root is looked at first.
	dir := cmp.Or(g.cfg.Dir, ".")
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("openapi: reading the application's source in %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("openapi: reading the application's source in %s: it isn't a directory", dir)
	}

	loaded, err := packages.Load(&packages.Config{
		Dir:  g.cfg.Dir,
		Fset: g.fset,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedTypes | packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedModule,
	}, patterns...)
	if err != nil {
		if _, missing := exec.LookPath("go"); missing != nil {
			return fmt.Errorf("openapi: reading the application's source needs the go command, which isn't on the PATH: %w", missing)
		}

		// The loader's error is text alone, with nothing in it to match,
		// so it isn't wrapped.
		return fmt.Errorf("openapi: reading the application's source in %s: %v", dir, err)
	}

	var problems []packages.Error
	for _, pkg := range loaded {
		// A handler in a package that has no source to read, such as one a
		// test registered, costs its own route's documentation and a
		// warning, not the whole document.
		if len(pkg.GoFiles) == 0 && slices.Contains(patterns[1:], pkg.PkgPath) {
			continue
		}
		problems = append(problems, pkg.Errors...)
		if pkg.Types == nil || pkg.TypesInfo == nil {
			continue
		}
		g.pkgs[pkg.PkgPath] = pkg
		for _, file := range pkg.Syntax {
			g.index(pkg, file)
		}
	}

	return loadError(dir, problems)
}

// loadError returns the error for the problems that loading the packages
// in dir met, or nil when there are none. Each problem is there once: the
// go command compiles a package to list it, and the type checker then
// reports the same mistakes with the file's whole path, so the go
// command's copy is left out.
func loadError(dir string, problems []packages.Error) error {
	compiled := slices.ContainsFunc(problems, func(problem packages.Error) bool {
		return problem.Kind == packages.ParseError || problem.Kind == packages.TypeError
	})
	var lines []string
	for _, problem := range problems {
		// The compiler's output, as the go command passes it on, starts
		// with the package: "# shop".
		echoed := problem.Kind == packages.ListError && strings.HasPrefix(problem.Msg, "# ")
		if compiled && echoed {
			continue
		}
		if line := problem.Error(); !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}

	switch {
	case len(lines) == 0:
		return nil
	case compiled:
		return fmt.Errorf("openapi: the application's source doesn't compile, so its handlers can't be read:\n%s", strings.Join(lines, "\n"))
	case !inModule(dir):
		return fmt.Errorf("openapi: %s isn't in a Go module, so its packages can't be loaded: there is no go.mod there or in a directory above it", dir)
	}

	return fmt.Errorf("openapi: the application's packages in %s can't be loaded, so its handlers can't be read:\n%s", dir, strings.Join(lines, "\n"))
}

// inModule reports whether dir or a directory above it has a go.mod,
// which is where the go command looks for one.
func inModule(dir string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// index records the declarations and doc comments of file.
func (g *generator) index(pkg *packages.Package, file *ast.File) {
	if key := packageDocKey(pkg); file.Doc != nil && g.docs[key] == "" {
		g.docs[key] = docText(file.Doc)
	}

	g.indexVars(pkg, file)
	g.indexDirectives(pkg, file)
	g.indexInstances(pkg, file)
	g.indexRegistrations(pkg, file)

	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func); ok && decl.Body != nil {
				g.funcs[fn] = funcDecl{decl, pkg}
			}
		case *ast.GenDecl:
			for _, s := range decl.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					doc := s.Doc
					if doc == nil && len(decl.Specs) == 1 {
						doc = decl.Doc
					}
					g.docs[s.Name.Pos()] = docText(doc)
					if st, ok := s.Type.(*ast.StructType); ok {
						g.indexFields(st)
					}
				case *ast.ValueSpec:
					doc := cmp.Or(s.Doc, s.Comment)
					if doc == nil && len(decl.Specs) == 1 {
						doc = decl.Doc
					}
					for _, name := range s.Names {
						g.docs[name.Pos()] = docText(doc)
					}
				}
			}
		}
	}
}

// indexInstances records the type arguments that file uses each generic
// function with, and each method of a generic type, where it names one as
// a value: that is how a handler is registered, and the route table then
// has it without them. A call says nothing of a route, and a function
// that calls a generic handler is documented with the types it calls it
// with. A use with another function's type parameters, as List[T] inside
// a generic helper, names no types and is left out.
func (g *generator) indexInstances(pkg *packages.Package, file *ast.File) {
	info := pkg.TypesInfo
	called := map[ast.Node]bool{}
	record := func(fn *types.Func, args *types.TypeList) {
		list := typeArgs(args)
		if len(list) == 0 {
			return
		}
		same := func(known []types.Type) bool { return slices.EqualFunc(known, list, types.Identical) }
		if !slices.ContainsFunc(g.instances[fn.Origin()], same) {
			g.instances[fn.Origin()] = append(g.instances[fn.Origin()], list)
		}
	}

	// A call is visited before the function it calls.
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			// Calls to a generic handler don't register a route, whereas
			// calls to a generic handler or middleware factory instantiate
			// the factory to produce the route's closure.
			if fn := callee(info, node); fn == nil || (!returnsHandler(fn.Signature()) && !returnsMiddleware(fn.Signature())) {
				if id := calleeIdent(node); id != nil {
					called[id] = true
				}
				called[ast.Unparen(node.Fun)] = true
			}
		case *ast.Ident:
			instance, generic := info.Instances[node]
			if fn, ok := info.Uses[node].(*types.Func); ok && generic && !called[node] {
				record(fn, instance.TypeArgs)
			}
		case *ast.SelectorExpr:
			selection := info.Selections[node]
			if selection == nil || selection.Kind() != types.MethodVal || called[node] {
				break
			}
			if method, ok := selection.Obj().(*types.Func); ok {
				record(method, receiverArgs(method))
			}
		}

		return true
	})
}

// typeArgs returns the concrete type arguments in args, or nil when args
// is empty or still contains a type parameter.
func typeArgs(args *types.TypeList) []types.Type {
	if args == nil || args.Len() == 0 {
		return nil
	}
	list := make([]types.Type, args.Len())
	for i := range list {
		list[i] = args.At(i)
	}
	if slices.ContainsFunc(list, parameterized) {
		return nil
	}

	return list
}

// indexRegistrations records calls to *routing.Router's route registration
// methods whose handler argument is a function literal, an instantiated
// generic function or method of a generic type, or a direct call to a
// generic handler factory, along with its HTTP methods and static path.
func (g *generator) indexRegistrations(pkg *packages.Package, file *ast.File) {
	info := pkg.TypesInfo
	for _, decl := range file.Decls {
		var owner *types.Func
		if fn, ok := decl.(*ast.FuncDecl); ok {
			if obj, ok := info.Defs[fn.Name].(*types.Func); ok {
				owner = obj.Origin()
			}
		}
		g.indexDeclRegistrations(info, owner, decl)
	}
}

func (g *generator) indexDeclRegistrations(info *types.Info, owner *types.Func, decl ast.Decl) {
	// groups maps a Group callback's router parameter to the receiver
	// expression Group was called on, when that parameter isn't reassigned
	// in the callback.
	groups := map[*types.Var]ast.Expr{}

	ast.Inspect(decl, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, fn := routerMethod(info, call)
		if fn == nil {
			return true
		}

		switch funcKey(fn) {
		case routingPkg + ".Router.Group":
			if len(call.Args) != 1 {
				return true
			}
			lit, ok := ast.Unparen(call.Args[0]).(*ast.FuncLit)
			if !ok || lit.Type.Params == nil || len(lit.Type.Params.List) != 1 || len(lit.Type.Params.List[0].Names) != 1 {
				return true
			}
			param, ok := info.Defs[lit.Type.Params.List[0].Names[0]].(*types.Var)
			if ok && !assignedIn(info, lit.Body, param) {
				groups[param] = sel.X
			}
		case routingPkg + ".Router.Get":
			g.recordRegistration(info, owner, groups, sel.X, []string{http.MethodGet, http.MethodHead}, call.Args, 0, 1)
		case routingPkg + ".Router.Post":
			g.recordRegistration(info, owner, groups, sel.X, []string{http.MethodPost}, call.Args, 0, 1)
		case routingPkg + ".Router.Put":
			g.recordRegistration(info, owner, groups, sel.X, []string{http.MethodPut}, call.Args, 0, 1)
		case routingPkg + ".Router.Patch":
			g.recordRegistration(info, owner, groups, sel.X, []string{http.MethodPatch}, call.Args, 0, 1)
		case routingPkg + ".Router.Delete":
			g.recordRegistration(info, owner, groups, sel.X, []string{http.MethodDelete}, call.Args, 0, 1)
		case routingPkg + ".Router.Options":
			g.recordRegistration(info, owner, groups, sel.X, []string{http.MethodOptions}, call.Args, 0, 1)
		case routingPkg + ".Router.Match":
			if len(call.Args) != 3 {
				return true
			}
			methods, ok := constMethods(info, call.Args[0])
			if ok && slices.Contains(methods, http.MethodGet) && !slices.Contains(methods, http.MethodHead) {
				methods = append(methods, http.MethodHead)
			}
			g.recordRegistration(info, owner, groups, sel.X, methods, call.Args, 1, 2)
		}

		return true
	})
}

// routerMethod returns the selector and method called by a method-value
// call on *routing.Router, or nil otherwise.
func routerMethod(info *types.Info, call *ast.CallExpr) (*ast.SelectorExpr, *types.Func) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, nil
	}
	selection := info.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodVal {
		return nil, nil
	}
	fn, ok := selection.Obj().(*types.Func)
	if !ok || !strings.HasPrefix(funcKey(fn), routingPkg+".Router.") {
		return nil, nil
	}

	return sel, fn
}

func (g *generator) recordRegistration(info *types.Info, owner *types.Func, groups map[*types.Var]ast.Expr, recv ast.Expr, methods []string, args []ast.Expr, uriIdx, handlerIdx int) {
	if len(args) <= max(uriIdx, handlerIdx) {
		return
	}
	uri, hasURI := constString(info, args[uriIdx])
	path := ""
	if hasURI {
		path = staticRoutePath(info, groups, recv, uri)
	}
	if owner != nil {
		if lit := unwrapFuncLit(info, args[handlerIdx]); lit != nil && (len(methods) > 0 || path != "") {
			g.closureRegs[owner] = append(g.closureRegs[owner], closureReg{
				lit:     lit,
				methods: methods,
				path:    path,
			})
		}
	}
	if !hasURI || len(methods) == 0 {
		return
	}
	fn, targs := genericHandler(info, args[handlerIdx])
	if fn == nil {
		return
	}
	g.registrations[fn] = append(g.registrations[fn], registration{
		args:    targs,
		methods: methods,
		path:    path,
	})
}

func unwrapFuncLit(info *types.Info, expr ast.Expr) *ast.FuncLit {
	expr = ast.Unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok && len(call.Args) == 1 && info.Types[call.Fun].IsType() {
		expr = ast.Unparen(call.Args[0])
	}
	lit, _ := expr.(*ast.FuncLit)

	return lit
}

// genericHandler returns the origin function and concrete type arguments
// named by expr when expr is an instantiated generic function, a method
// value of a generic type, or a direct call to a generic handler factory.
func genericHandler(info *types.Info, expr ast.Expr) (*types.Func, []types.Type) {
	expr = ast.Unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok && len(call.Args) == 1 && info.Types[call.Fun].IsType() {
		expr = ast.Unparen(call.Args[0])
	}
	if call, ok := expr.(*ast.CallExpr); ok && isHandlerType(info.TypeOf(call)) {
		expr = ast.Unparen(call.Fun)
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if selection := info.Selections[sel]; selection != nil && selection.Kind() == types.MethodVal {
			if method, ok := selection.Obj().(*types.Func); ok {
				if args := typeArgs(receiverArgs(method)); len(args) > 0 {
					return method.Origin(), args
				}
			}

			return nil, nil
		}
	}

	switch indexed := expr.(type) {
	case *ast.IndexExpr:
		expr = ast.Unparen(indexed.X)
	case *ast.IndexListExpr:
		expr = ast.Unparen(indexed.X)
	}

	var id *ast.Ident
	switch expr := expr.(type) {
	case *ast.Ident:
		id = expr
	case *ast.SelectorExpr:
		id = expr.Sel
	}
	if id == nil {
		return nil, nil
	}
	instance, generic := info.Instances[id]
	fn, ok := info.Uses[id].(*types.Func)
	if !ok || !generic {
		return nil, nil
	}
	args := typeArgs(instance.TypeArgs)
	if len(args) == 0 {
		return nil, nil
	}

	return fn.Origin(), args
}

// constMethods returns the upper-cased HTTP methods of a non-empty
// constant []string literal, or false for anything else.
func constMethods(info *types.Info, expr ast.Expr) ([]string, bool) {
	lit, ok := ast.Unparen(expr).(*ast.CompositeLit)
	if !ok || len(lit.Elts) == 0 {
		return nil, false
	}
	methods := make([]string, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		method, ok := constString(info, elt)
		if !ok {
			return nil, false
		}
		methods = append(methods, strings.ToUpper(method))
	}

	return methods, true
}

// staticRoutePath rebuilds the known static path of a registration by
// walking outward through constant Prefix calls, derived routers, and
// enclosing Group callbacks, stopping at anything the source doesn't show.
func staticRoutePath(info *types.Info, groups map[*types.Var]ast.Expr, recv ast.Expr, uri string) string {
	path := joinRoutePath("", uri)
	seen := map[*types.Var]bool{}
	for expr := recv; expr != nil; {
		switch e := ast.Unparen(expr).(type) {
		case *ast.CallExpr:
			sel, fn := routerMethod(info, e)
			if fn == nil {
				return path
			}
			switch funcKey(fn) {
			case routingPkg + ".Router.Prefix":
				if len(e.Args) != 1 {
					return path
				}
				prefix, ok := constString(info, e.Args[0])
				if !ok {
					return path
				}
				path = joinRoutePath(prefix, path)
				expr = sel.X
			case routingPkg + ".Router.Name",
				routingPkg + ".Router.Domain",
				routingPkg + ".Router.Middleware",
				routingPkg + ".Router.Without",
				routingPkg + ".Router.WithHead",
				routingPkg + ".Router.JSON",
				routingPkg + ".Router.Where",
				routingPkg + ".Router.Limits",
				routingPkg + ".Router.Timeout":
				expr = sel.X
			default:
				return path
			}
		case *ast.Ident:
			v, ok := info.Uses[e].(*types.Var)
			if !ok || seen[v] {
				return path
			}
			outer, ok := groups[v]
			if !ok {
				return path
			}
			seen[v] = true
			expr = outer
		default:
			return path
		}
	}

	return path
}

// assignedIn reports whether body assigns to, redeclares, or takes the
// address of v.
func assignedIn(info *types.Info, body *ast.BlockStmt, v *types.Var) bool {
	if body == nil {
		return false
	}
	found := false
	check := func(expr ast.Expr) {
		if id, ok := ast.Unparen(expr).(*ast.Ident); ok && info.Uses[id] == v {
			found = true
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}
		switch node := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range node.Lhs {
				check(lhs)
			}
		case *ast.RangeStmt:
			check(node.Key)
			check(node.Value)
		case *ast.UnaryExpr:
			if node.Op == token.AND {
				check(node.X)
			}
		}

		return !found
	})

	return found
}

// joinRoutePath mirrors go.laravel.com/routing's join: one leading slash
// and no trailing slash (except "/").
func joinRoutePath(prefix, uri string) string {
	joined := strings.Trim(prefix, "/") + "/" + strings.Trim(uri, "/")

	return "/" + strings.Trim(joined, "/")
}

// pathMatches reports whether known equals uri or is a suffix of uri at a
// segment boundary, after slash normalisation matching routing.Router.
func pathMatches(uri, known string) bool {
	uri = joinRoutePath("", uri)
	known = joinRoutePath("", known)

	return uri == known || (known != "/" && strings.HasSuffix(uri, known))
}

// receiverArgs returns the type arguments of the generic type that method
// is selected from, as Product is of Box[Product]{}.Show. It is nil for a
// function, and for a method of a type that has none.
func receiverArgs(method *types.Func) *types.TypeList {
	recv := method.Signature().Recv()
	if recv == nil {
		return nil
	}
	t := types.Unalias(recv.Type())
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	named, ok := t.(*types.Named)
	if !ok {
		return nil
	}

	return named.TypeArgs()
}

// parameterized reports whether t is a type parameter or is made of one,
// as []T and Page[T] are.
func parameterized(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.TypeParam:
		return true
	case *types.Pointer:
		return parameterized(t.Elem())
	case *types.Slice:
		return parameterized(t.Elem())
	case *types.Array:
		return parameterized(t.Elem())
	case *types.Map:
		return parameterized(t.Key()) || parameterized(t.Elem())
	case *types.Named:
		for arg := range t.TypeArgs().Types() {
			if parameterized(arg) {
				return true
			}
		}
	}

	return false
}

// indexFields records the doc comment of each field of st, or the comment
// at the end of its line when it has none, and does the same for the
// structs declared inside it. A comment over several names documents each.
func (g *generator) indexFields(st *ast.StructType) {
	for _, field := range st.Fields.List {
		doc := docText(cmp.Or(field.Doc, field.Comment))
		for _, name := range field.Names {
			g.docs[name.Pos()] = doc
		}
		if nested, ok := field.Type.(*ast.StructType); ok {
			g.indexFields(nested)
		}
	}
}

// packageDocKey is where a package's doc comment is kept in docs: no name
// is declared at position -1-n, so the key can't collide.
func packageDocKey(pkg *packages.Package) token.Pos {
	if len(pkg.Syntax) == 0 {
		return token.NoPos
	}

	return -pkg.Syntax[0].Pos() - 1
}

// warn reports something the document leaves out, at pos, for the route
// being built. The same message at the same place for the same route is
// reported once, however often the walk comes back to it, as it does when
// a handler calls one helper twice. Another route that meets the same
// problem reports it again, under its own name. The message starts in
// lower case and says what the document has instead, or what to change.
func (g *generator) warn(pos token.Pos, message string) {
	w := Warning{Route: g.route, Pos: g.position(pos), Message: message}
	if g.warned[w] {
		return
	}
	g.warned[w] = true
	g.warnings = append(g.warnings, w)
}

// note reports a choice the generator made that the author may want to
// make themselves. Unlike a warning, it leaves nothing out of the document.
func (g *generator) note(pos token.Pos, message string) {
	w := Warning{Route: g.route, Pos: g.position(pos), Message: message, Advisory: true}
	if g.warned[w] {
		return
	}
	g.warned[w] = true
	g.warnings = append(g.warnings, w)
}

// position returns pos as a file and line relative to the application's
// root, or "" for no position.
func (g *generator) position(pos token.Pos) string {
	if !pos.IsValid() {
		return ""
	}
	at := g.fset.Position(pos)
	name := at.Filename
	if rel, err := filepath.Rel(g.cfg.Dir, name); err == nil && !strings.HasPrefix(rel, "..") {
		name = filepath.ToSlash(rel)
	}

	return fmt.Sprintf("%s:%d", name, at.Line)
}

// param matches a parameter in a route's URI, braces and all: {post},
// {post:slug}, {id?}, or {path...}.
var param = regexp.MustCompile(`\{([^}]+)\}`)

// openAPIPath returns uri in OpenAPI's form and its parameters' names, so
// "/posts/{post:slug}" is "/posts/{post}".
func openAPIPath(uri string) (path string, params []string) {
	path = param.ReplaceAllStringFunc(uri, func(segment string) string {
		name := strings.Trim(segment, "{}")
		name, _, _ = strings.Cut(name, ":")
		name = strings.TrimSuffix(strings.TrimSuffix(name, "?"), "...")
		params = append(params, name)

		return "{" + name + "}"
	})

	return path, params
}

// stripTypeArgs removes balanced [...] type argument lists from a runtime
// symbol name, so that a "/" inside type arguments can't split the package
// path and a generic factory keeps its trailing closure steps. Unbalanced
// brackets or empty "[]" are left intact so malformed names don't match.
func stripTypeArgs(name string) string {
	if !strings.ContainsAny(name, "[]") {
		return name
	}
	var out strings.Builder
	depth := 0
	inside := 0
	for _, r := range name {
		switch r {
		case '[':
			if depth == 0 {
				inside = 0
			} else {
				inside++
			}
			depth++
		case ']':
			if depth == 0 {
				return name
			}
			depth--
			if depth == 0 && inside == 0 {
				return name
			}
			if depth > 0 {
				inside++
			}
		default:
			if depth == 0 {
				out.WriteRune(r)
			} else {
				inside++
			}
		}
	}
	if depth != 0 {
		return name
	}

	return out.String()
}

// splitHandler splits a route's handler, such as "app/handlers/posts.Index"
// or "app/handlers/posts.(*Posts).Index-fm", into its package and the rest,
// with balanced type argument lists stripped first.
func splitHandler(handler string) (pkg, symbol string) {
	handler = stripTypeArgs(handler)
	slash := strings.LastIndex(handler, "/")
	dot := strings.Index(handler[slash+1:], ".")
	if dot < 0 || strings.ContainsAny(handler, " \t") {
		return "", ""
	}

	return handler[:slash+1+dot], strings.TrimSuffix(handler[slash+1+dot+1:], "-fm")
}

// handler finds the declaration or resolved closure of a route's handler.
// Named lookup runs first so a real method named func1 stays a method.
func (g *generator) handler(route web.Route, method string) (fn *types.Func, cl *resolvedClosure, near token.Pos, why string, isClosure bool) {
	path, symbol := splitHandler(route.Handler)
	pkg := g.pkgs[path]
	if pkg == nil {
		return nil, nil, token.NoPos, fmt.Sprintf("the handler %s isn't in a package whose source could be read", route.Handler), looksLikeClosure(symbol)
	}

	if found := lookupFunc(pkg, symbol); found != nil {
		return found, nil, found.Pos(), "", false
	}

	cl, near, reason, isClosure := g.resolveClosure(pkg, symbol, roleHandler, method, route.URI)
	if cl != nil {
		return nil, cl, cl.lit.Pos(), "", true
	}
	if reason != "" {
		return nil, nil, near, fmt.Sprintf("the handler %s couldn't be read (%s), so its request and responses aren't documented: declare it as a function", route.Handler, reason), true
	}
	if isClosure && g.closuresOff {
		g.warnClosuresOff()

		return nil, nil, token.NoPos, "", true
	}

	return nil, nil, token.NoPos, fmt.Sprintf("the handler %s wasn't found in its package", route.Handler), isClosure
}

// warnClosuresOff reports, once a run, that closures aren't documented
// because the canary found this Go release names them differently.
func (g *generator) warnClosuresOff() {
	if g.closuresWarned {
		return
	}
	g.closuresWarned = true
	g.warn(token.NoPos, fmt.Sprintf("closure resolution is off: %s names closures differently than expected, so closure handlers and closure middleware aren't documented until laravel-go-openapi is updated", runtime.Version()))
}

// operation documents one method of route. It returns nil for a handler
// that //openapi:hide leaves out.
func (g *generator) operation(route web.Route, method string, params []string) *spec.Operation {
	g.unbound = nil
	g.usedUnbound = false
	defer func() {
		g.unbound = nil
		g.usedUnbound = false
	}()

	b := &builder{
		g:      g,
		route:  route,
		op:     &spec.Operation{Responses: spec.NewMap[*spec.Response]()},
		params: map[string]*spec.Parameter{},
		status: map[int]*outcome{},

		passing: map[int][][]headerUse{},
	}

	fn, cl, near, why, isClosure := g.handler(route, method)
	pkgPath, symbol := splitHandler(route.Handler)
	decl, read := funcDecl{}, false
	if fn != nil {
		decl, read = g.funcs[fn.Origin()]
	}
	var own, shared []*directive
	switch {
	case read:
		own, shared = g.directives[decl.decl.Name.Pos()], g.packageDirectives[decl.pkg][token.NoPos]
	case cl != nil:
		shared = g.packageDirectives[cl.decl.pkg][token.NoPos]
		if isHandlerFactory(cl.decl.pkg, cl.decl.decl) {
			own = g.directives[cl.decl.decl.Name.Pos()]
		}
	}
	if first(own, "hide") != nil || first(shared, "hide") != nil {
		return nil
	}

	for _, name := range params {
		p := &spec.Parameter{Name: name, In: "path", Required: true, Schema: &spec.Schema{Type: "string"}}
		b.params[name] = p
		b.op.Parameters = append(b.op.Parameters, p)
	}
	if strings.Contains(route.URI, "?}") {
		g.warn(token.NoPos, "the route has an optional path parameter, which OpenAPI can't say: it is documented as required")
	}

	b.middleware()
	if isClosure {
		b.op.OperationID = route.Name
	} else {
		b.op.OperationID = cmp.Or(route.Name, operationID(pkgPath, symbol))
	}
	g.coverage.Operations++

	switch {
	case cl != nil:
		// A factory's plain doc comment describes the factory, not the
		// endpoint, so only explicit //openapi: directives supply prose.
		b.op.Tags = b.tag(cl.decl.pkg, route, append(slices.Clone(own), shared...))
		if d := first(own, "summary"); d != nil {
			b.op.Summary = d.args
		}
		if described := named(own, "description"); len(described) > 0 {
			b.op.Description = text(described)
		}
		b.op.Description, b.op.Deprecated = deprecation(own, "", b.op.Description)
		if b.op.Summary == "" {
			g.undocumented(cl.lit.Pos(), cl.decl.pkg.Name+"."+symbol)
		} else {
			g.coverage.Summarized++
		}

		b.declared = g.declaredResponses(own)
		b.place(g.declaredHeaders(own), false)
		bound, unbound, warnMsg := g.resolveTypeArgs(cl.owner, ownerName(cl.decl.pkg, cl.owner), "handler", method, route.URI, true)
		b.typeArgs = bound
		if warnMsg != "" {
			g.unbound = unbound
			g.usedUnbound = false
		}
		b.walkClosure(cl.decl.pkg, cl.lit, bound)
		b.declare(b.declared)
		if warnMsg != "" && g.usedUnbound {
			g.warn(cl.owner.Pos(), warnMsg)
		}
		b.finish(true)

		return b.op
	case fn == nil:
		if why != "" {
			g.warn(near, why)
		}
		b.op.Tags = b.tag(g.pkgs[pkgPath], route, nil)
		b.finish(false)
		g.undocumented(token.NoPos, route.Handler)

		return b.op
	case !read:
		g.warn(fn.Pos(), fmt.Sprintf("the handler %s has no body that could be read", route.Handler))
		b.finish(false)
		g.undocumented(token.NoPos, route.Handler)

		return b.op
	}

	// Prose is the author's to choose, so a directive replaces what the
	// doc comment gives.
	doc := docText(decl.decl.Doc)
	b.op.Tags = b.tag(decl.pkg, route, append(slices.Clone(own), shared...))
	b.op.Summary, b.op.Description, _ = summarize(doc, fn.Name())
	g.restated(own, doc, fn.Name())
	if d := first(own, "summary"); d != nil {
		b.op.Summary = d.args
	}
	if described := named(own, "description"); len(described) > 0 {
		b.op.Description = text(described)
	}
	b.op.Description, b.op.Deprecated = deprecation(own, doc, b.op.Description)
	if b.op.Summary == "" {
		g.undocumented(fn.Pos(), decl.pkg.Name+"."+strings.TrimSuffix(symbol, "-fm"))
	} else {
		g.coverage.Summarized++
	}

	b.declared = g.declaredResponses(own)
	b.place(g.declaredHeaders(own), false)
	b.typeArgs = g.handlerTypes(fn, decl.pkg.Name+"."+bareSymbol(symbol), method, route.URI)
	b.walk(decl, nil, nil, 0)
	b.declare(b.declared)
	b.finish(true)

	return b.op
}

// handlerTypes returns the type arguments of a named handler that has type
// parameters, setting g.unbound and warning immediately when none settle.
func (g *generator) handlerTypes(fn *types.Func, name, method, uri string) map[*types.TypeParam]types.Type {
	bound, unbound, warnMsg := g.resolveTypeArgs(fn, name, "handler", method, uri, true)
	if warnMsg != "" {
		g.unbound = unbound
		g.warn(fn.Pos(), warnMsg)
	}

	return bound
}

// resolveTypeArgs resolves the type arguments of a generic handler or
// factory fn. The route table has none of them, so when the application's
// source uses fn with one list of type arguments and no other, that list
// is used.
//
// With several lists and matchReg set, it matches the route by HTTP method
// and the static path of each registration on *routing.Router (exact or a
// suffix at a segment boundary), resolving when every matching registration
// agrees on one list of type arguments. Otherwise it returns the unbound
// type parameters and the fallback warning message for the caller to emit.
func (g *generator) resolveTypeArgs(fn *types.Func, name, role, method, uri string, matchReg bool) (bound map[*types.TypeParam]types.Type, unbound map[*types.TypeParam]bool, warnMsg string) {
	sig := fn.Signature()
	params := sig.TypeParams()
	if sig.Recv() != nil {
		params = sig.RecvTypeParams()
	}
	if params.Len() == 0 {
		return nil, nil, ""
	}

	bind := func(list []types.Type) map[*types.TypeParam]types.Type {
		args := map[*types.TypeParam]types.Type{}
		for i, arg := range list {
			args[params.At(i)] = arg
		}

		return args
	}

	uses := g.instances[fn.Origin()]
	if len(uses) == 1 && len(uses[0]) == params.Len() {
		return bind(uses[0]), nil, ""
	}
	if matchReg && len(uses) > 1 {
		if matched := g.matchRegistration(fn.Origin(), method, uri, params.Len()); matched != nil {
			return bind(matched), nil, ""
		}
	}

	unbound = map[*types.TypeParam]bool{}
	var names []string
	for tparam := range params.TypeParams() {
		unbound[tparam] = true
		names = append(names, tparam.Obj().Name())
	}
	found := "the application's source never uses it with its type arguments"
	if len(uses) > 0 {
		var written []string
		for _, args := range uses {
			list := make([]string, len(args))
			for i, arg := range args {
				list[i] = typeName(arg)
			}
			// The arguments go where the source writes them, after the
			// function's name or the receiver's.
			owner, member, _ := strings.Cut(name[strings.Index(name, ".")+1:], ".")
			one := fmt.Sprintf("%s[%s]", owner, strings.Join(list, ", "))
			if member != "" {
				one += "." + member
			}
			written = append(written, one)
		}
		found = fmt.Sprintf("the application uses it as %s: the route table doesn't say which this route has", series(written))
	}
	documented := "is documented by its constraint"
	if len(names) > 1 {
		documented = "are documented by their constraints"
	}
	warnMsg = fmt.Sprintf("the %s %s has type parameters, and %s, so %s %s. Call it from a plain function for each route to document its types",
		role, name, found, series(names), documented)

	return nil, unbound, warnMsg
}

// matchRegistration returns the single list of want type arguments shared
// by all indexed registrations of fn whose methods include method and
// whose known path matches uri, or nil when none or several distinct lists
// match.
func (g *generator) matchRegistration(fn *types.Func, method, uri string, want int) []types.Type {
	var matched []types.Type
	for _, reg := range g.registrations[fn.Origin()] {
		if len(reg.args) != want || !slices.Contains(reg.methods, method) || !pathMatches(uri, reg.path) {
			continue
		}
		if matched == nil {
			matched = reg.args
			continue
		}
		if !slices.EqualFunc(matched, reg.args, types.Identical) {
			return nil
		}
	}

	return matched
}

// series writes a list as a sentence does: "A", "A and B", "A, B, and C".
func series(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	}

	return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
}

// bareSymbol returns a handler's symbol as the source names it: without
// the type arguments, and without the parentheses and the star of a
// pointer receiver, so (*Box[...]).Open is Box.Open.
func bareSymbol(symbol string) string {
	return strings.NewReplacer("(", "", ")", "", "*", "").Replace(stripTypeArgs(symbol))
}

// undocumented records that the operation being built has no summary.
func (g *generator) undocumented(pos token.Pos, handler string) {
	at := g.position(pos)
	for i, one := range g.coverage.Undocumented {
		if one.Pos == at && one.Handler == handler {
			g.coverage.Undocumented[i].Routes = append(one.Routes, g.route)
			return
		}
	}
	g.coverage.Undocumented = append(g.coverage.Undocumented, Undocumented{Pos: at, Handler: handler, Routes: []string{g.route}})
	if g.cfg.RequireSummaries {
		g.warn(pos, fmt.Sprintf("the handler %s has no summary: start its doc comment with one, or add //openapi:summary", handler))
	}
}

// operationID names an operation whose route has no name after its
// handler, so app/handlers/posts.Index is "posts.index". A handler with
// type parameters is named without them: the route table has List[...]
// and Box[...].Show, which are "posts.list" and "posts.box.show".
func operationID(pkgPath, symbol string) string {
	symbol = bareSymbol(symbol)
	if pkgPath == "" {
		return ""
	}
	parts := []string{pkgPath[strings.LastIndex(pkgPath, "/")+1:]}
	for part := range strings.SplitSeq(symbol, ".") {
		// A symbol the runtime spells some other way may leave a segment
		// empty, which names nothing.
		if part != "" {
			parts = append(parts, strings.ToLower(part[:1])+part[1:])
		}
	}

	return strings.Join(parts, ".")
}

// tag groups the operation with the others its package handles, and
// describes the group with the package's doc comment. Routes declared in
// the routes package itself are grouped by their first path segment. A
// //openapi:tag on the package renames its group, and on the handler
// chooses the handler's groups.
func (b *builder) tag(pkg *packages.Package, route web.Route, list []*directive) []string {
	name, description := "", ""
	if pkg != nil && pkg.Name != "routes" && pkg.Name != "main" {
		name = pkg.Name
		description = describe(b.g.docs[packageDocKey(pkg)], "Package "+pkg.Name)
	} else {
		segments := strings.Split(strings.Trim(route.URI, "/"), "/")
		if len(segments) > 1 {
			segments = segments[1:] // Past the API prefix.
		}
		name = segments[0]
	}
	if name != "" && !strings.HasPrefix(name, "{") {
		name = strings.ToUpper(name[:1]) + name[1:]
	} else {
		name = ""
	}

	var renamed string
	var chosen []string
	for _, d := range named(list, "tag") {
		if pkg != nil && slices.Contains(b.g.packageDirectives[pkg][token.NoPos], d) {
			renamed = cmp.Or(renamed, d.args)
		} else if !slices.Contains(chosen, d.args) {
			chosen = append(chosen, d.args)
		}
	}
	name = cmp.Or(renamed, name)

	if len(chosen) == 0 {
		if name == "" {
			return nil
		}
		chosen = []string{name}
	}
	for _, one := range chosen {
		// The package's doc comment describes the package's own group.
		if one == name {
			if description != "" && !slices.Contains(b.g.describedBy[one], pkg.PkgPath) {
				b.g.describedBy[one] = append(b.g.describedBy[one], pkg.PkgPath)
			}
			b.g.tags[one] = cmp.Or(b.g.tags[one], description)
		} else if _, ok := b.g.tags[one]; !ok {
			b.g.tags[one] = ""
		}
	}

	return chosen
}

// tagList orders the operations' groups: those Config.Tags names first, in
// its order, then the rest by name.
func (g *generator) tagList() []spec.Tag {
	var list []spec.Tag
	listed := map[string]string{}
	for _, tag := range g.cfg.Tags {
		if _, ok := listed[tag.Name]; ok {
			g.warn(token.NoPos, fmt.Sprintf("Options.Tags lists %q twice: the first is used", tag.Name))
			continue
		}
		listed[tag.Name] = tag.Description
		description, ok := g.tags[tag.Name]
		if !ok {
			g.warn(token.NoPos, fmt.Sprintf("Options.Tags lists %q, which no operation has: it is left out", tag.Name))
			continue
		}
		list = append(list, spec.Tag{Name: tag.Name, Description: cmp.Or(tag.Description, description)})
	}
	for _, name := range slices.Sorted(maps.Keys(g.tags)) {
		if _, ok := listed[name]; !ok {
			list = append(list, spec.Tag{Name: name, Description: g.tags[name]})
		}
	}

	for _, name := range slices.Sorted(maps.Keys(g.describedBy)) {
		if describers := g.describedBy[name]; len(describers) > 1 && listed[name] == "" {
			g.warn(token.NoPos, fmt.Sprintf("the doc comments of %s all describe the tag %q, and the document has the first: describe it in Options.Tags",
				strings.Join(describers, ", "), name))
		}
	}

	return list
}
