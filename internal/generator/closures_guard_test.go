package generator

import (
	"go/token"
	"go/types"
	"iter"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.laravel.com/routing"
	"go.laravel.com/web"
	"golang.org/x/tools/go/packages"
)

// guardLoc records the runtime function name and entry file:line of a
// closure observed when executing it.
type guardLoc struct {
	name string
	file string
	line int
}

// guardRecord captures the caller closure's runtime entry position.
//
//go:noinline
func guardRecord(dst *guardLoc) {
	pc, _, _, ok := runtime.Caller(1)
	if !ok {
		return
	}
	fn := runtime.FuncForPC(pc)
	if fn == nil {
		return
	}
	file, line := fn.FileLine(fn.Entry())
	*dst = guardLoc{name: fn.Name(), file: file, line: line}
}

// guardNever is false at run time but not a constant, so the compiler
// numbers closures inside "if guardNever" without spawning goroutines.
var guardNever bool

//go:noinline
func guardNoop(int) {}

//go:noinline
func guardNoInlineGroup(r *routing.Router, fn func(*routing.Router)) {
	r.Group(fn)
}

func guardIter(yield func(int) bool) {
	yield(1)
}

func guardSmallHandlerFactory(dst *guardLoc) web.Handler {
	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
}

func guardSmallMiddlewareFactory(dst *guardLoc) web.MiddlewareFunc {
	return func(r *web.Request, next web.Next) *web.Response {
		guardRecord(dst)
		return next(r)
	}
}

type guardReceiver struct{}

func (guardReceiver) makeVal(dst *guardLoc) web.Handler {
	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
}

func (*guardReceiver) makePtr(dst *guardLoc) web.Handler {
	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
}

func guardGenericFactory[T any](dst *guardLoc) web.Handler {
	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
}

type guardGenericBox[T any] struct{}

func (*guardGenericBox[T]) make(dst *guardLoc) web.Handler {
	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
}

func guardDecorator(h web.Handler, dst *guardLoc) web.Handler {
	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return h(r)
	}
}

func guardAmbiguousAfterDead(dst *guardLoc) (web.Handler, web.Handler) {
	if false {
		_ = func(r *web.Request) *web.Response { return web.NoContent() }
	}
	first := func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
	second := func(r *web.Request) *web.Response { return web.NoContent() }

	return first, second
}

func guardDeadElseBranch(dst *guardLoc) (web.Handler, web.Handler) {
	if true {
		_ = 1
	} else {
		_ = func(r *web.Request) *web.Response { return web.NoContent() }
	}
	h1 := func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
	h2 := func(r *web.Request) *web.Response { return web.NoContent() }

	return h1, h2
}

func guardDeadConstAndCond(dst *guardLoc) (web.Handler, web.Handler) {
	const never = false
	if never && func() bool { return false }() {
		_ = func(r *web.Request) *web.Response { return web.NoContent() }
	}
	h1 := func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
	h2 := func(r *web.Request) *web.Response { return web.NoContent() }

	return h1, h2
}

func guardDeadAfterConstSwitch(dst *guardLoc) (web.Handler, web.Handler) {
	const mode = 1
	switch mode {
	case 2:
		_ = func(r *web.Request) *web.Response { return web.NoContent() }
	}
	h1 := func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
	h2 := func(r *web.Request) *web.Response { return web.NoContent() }

	return h1, h2
}

func guardDeadAfterConstFor(dst *guardLoc) (web.Handler, web.Handler) {
	for false {
		_ = func(r *web.Request) *web.Response { return web.NoContent() }
	}
	h1 := func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
	h2 := func(r *web.Request) *web.Response { return web.NoContent() }

	return h1, h2
}

func guardDeadNonHandlerBeforeHandler(dst *guardLoc) web.Handler {
	if false {
		_ = func() {}
	}

	return func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	}
}

func guardAmbiguousMiddlewareAfterDead(dst *guardLoc) web.MiddlewareFunc {
	if false {
		_ = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response { return next(r) })
	}
	first := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		guardRecord(dst)
		return next(r)
	})
	_ = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response { return next(r) })

	return first
}

type guardNamedMethod struct{}

func (*guardNamedMethod) func1(r *web.Request) *web.Response {
	guardRecord(&guardMethodLoc)
	return web.NoContent()
}

var (
	guardMethodLoc      guardLoc
	guardPkgVarLoc      guardLoc
	guardInitFuncLoc    guardLoc
	guardPkgFactoryLoc  guardLoc
	guardPkgVarHandler  = func(r *web.Request) *web.Response { guardRecord(&guardPkgVarLoc); return web.NoContent() }
	guardPkgFromFactory = guardSmallHandlerFactory(&guardPkgFactoryLoc)
	guardInitHandler    web.Handler
)

func init() {
	guardInitHandler = func(r *web.Request) *web.Response {
		guardRecord(&guardInitFuncLoc)
		return web.NoContent()
	}
}

func guardBaseHandler(r *web.Request) *web.Response {
	return web.NoContent()
}

func guardMountAll(r *routing.Router, locs map[string]*guardLoc) {
	loc := func(key string) *guardLoc {
		l := &guardLoc{}
		locs[key] = l
		return l
	}

	// Sequential inline handlers.
	r.Get("/seq-1", func(r *web.Request) *web.Response {
		guardRecord(loc("h:/seq-1"))
		return web.NoContent()
	})
	r.Get("/seq-2", func(r *web.Request) *web.Response {
		guardRecord(loc("h:/seq-2"))
		return web.NoContent()
	})

	// Inline middleware and sibling middleware.
	r.Middleware(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		guardRecord(loc("m:/inline-mw"))
		return next(r)
	})).Get("/inline-mw", guardBaseHandler)

	// Direct handler and middleware factories.
	r.Get("/factory", guardSmallHandlerFactory(loc("h:/factory")))
	r.Middleware(guardSmallMiddlewareFactory(loc("m:/mw-factory"))).Get("/mw-factory", guardBaseHandler)

	// Inlined Group callback (small body) with inline handler and depth-3 nesting.
	r.Prefix("/grp").Group(func(r *routing.Router) {
		r.Get("/inline", func(r *web.Request) *web.Response {
			guardRecord(loc("h:/grp/inline"))
			return web.NoContent()
		})
		r.Prefix("/deep").Group(func(r *routing.Router) {
			r.Get("/leaf", func(r *web.Request) *web.Response {
				guardRecord(loc("h:/grp/deep/leaf"))
				return web.NoContent()
			})
		})
	})

	// Non-inlined Group-style callback calling inlined handler, middleware,
	// and generic-method factories: produces bare ".1" on the first step
	// under default builds and ".func1" under -N -l.
	guardNoInlineGroup(r.Prefix("/noinline"), func(r *routing.Router) {
		r.Get("/inline", func(r *web.Request) *web.Response {
			guardRecord(loc("h:/noinline/inline"))
			return web.NoContent()
		})
		r.Get("/inlined-factory", guardSmallHandlerFactory(loc("h:/noinline/inlined-factory")))
		r.Middleware(guardSmallMiddlewareFactory(loc("m:/noinline/inlined-mw"))).Get("/inlined-mw", guardBaseHandler)
		r.Get("/generic-method", (&guardGenericBox[int]{}).make(loc("h:/noinline/generic-method")))
	})

	// Value and pointer receiver method closures, plus generic function factory.
	var recv guardReceiver
	r.Get("/recv-val", recv.makeVal(loc("h:/recv-val")))
	r.Get("/recv-ptr", (&recv).makePtr(loc("h:/recv-ptr")))
	r.Get("/generic-fn", guardGenericFactory[string](loc("h:/generic-fn")))

	// defer/go/var _/constFalse&& all take a number; non-literal defer/go don't.
	defer func() {}()
	if guardNever {
		go func() {}()
	}
	var _ = func() {}
	const off = false
	_ = off && func() bool { return false }()
	defer guardNoop(1)
	if guardNever {
		go guardNoop(2)
	}
	r.Get("/after-defer-go", func(r *web.Request) *web.Response {
		guardRecord(loc("h:/after-defer-go"))
		return web.NoContent()
	})

	// Range-over-function: body literals become -rangeN (refused) and don't
	// shift the closure registered after the loop.
	var seq iter.Seq[int] = guardIter
	for range seq {
		r.Get("/inside-range", func(r *web.Request) *web.Response {
			guardRecord(loc("h:/inside-range"))
			return web.NoContent()
		})
	}
	r.Get("/after-range", func(r *web.Request) *web.Response {
		guardRecord(loc("h:/after-range"))
		return web.NoContent()
	})

	// Dead-code shapes: settled by direct registration, type-narrowed, or
	// refused when ambiguous.
	guardMountDeadSettled(r, loc("h:/dead-settled"))
	r.Get("/dead-typed", guardDeadNonHandlerBeforeHandler(loc("h:/dead-typed")))
	ambig1, _ := guardAmbiguousAfterDead(loc("h:/dead-ambig"))
	r.Get("/dead-ambig", ambig1)
	else1, _ := guardDeadElseBranch(loc("h:/dead-else"))
	r.Get("/dead-else", else1)
	and1, _ := guardDeadConstAndCond(loc("h:/dead-and"))
	r.Get("/dead-and", and1)
	sw1, _ := guardDeadAfterConstSwitch(loc("h:/dead-switch"))
	r.Get("/dead-switch", sw1)
	for1, _ := guardDeadAfterConstFor(loc("h:/dead-for"))
	r.Get("/dead-for", for1)
	r.Middleware(guardAmbiguousMiddlewareAfterDead(loc("m:/dead-mw-ambig"))).Get("/dead-mw-ambig", guardBaseHandler)

	// Package var holding factory result resolves; init var and func init() refuse.
	r.Get("/pkg-from-factory", guardPkgFromFactory)
	locs["h:/pkg-from-factory"] = &guardPkgFactoryLoc
	r.Get("/init-var", guardPkgVarHandler)
	locs["h:/init-var"] = &guardPkgVarLoc
	r.Get("/init-fn", guardInitHandler)
	locs["h:/init-fn"] = &guardInitFuncLoc

	// web.WrapMiddleware closure and handler decorator refuse.
	r.Middleware(web.WrapMiddleware(func(next http.Handler) http.Handler {
		guardRecord(loc("m:/wrap-mw"))
		return next
	})).Get("/wrap-mw", guardBaseHandler)
	r.Get("/decorator", guardDecorator(guardBaseHandler, loc("h:/decorator")))

	// Real method literally named func1 resolves as a named method.
	r.Get("/method-func1", (&guardNamedMethod{}).func1)
	locs["h:/method-func1"] = &guardMethodLoc
}

func guardMountDeadSettled(r *routing.Router, dst *guardLoc) {
	if false {
		_ = func(r *web.Request) *web.Response { return web.NoContent() }
	}
	r.Get("/dead-settled", func(r *web.Request) *web.Response {
		guardRecord(dst)
		return web.NoContent()
	})
}

// TestClosureNamingMatchesActiveGoCompiler registers real closures on
// routing.New() in every modelled and refused shape and checks that the
// resolver maps each runtime name to the exact source line reported by
// runtime.FuncForPC(pc).FileLine(entry), or refuses it.
//
// Run under default compiler flags and under -gcflags='-N -l' so both
// inlined (.1) and uninlined (.func1) compiler spellings are exercised.
func TestClosureNamingMatchesActiveGoCompiler(t *testing.T) {
	router := routing.New()
	locs := map[string]*guardLoc{}
	guardMountAll(router, locs)

	routes := router.Routes()
	if len(routes) == 0 {
		t.Fatal("no routes registered")
	}

	// Execute every route so each handler and middleware records its real
	// runtime PC and FileLine(entry) without any copied strings.
	handler, err := router.Handler()
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		req := httptest.NewRequest(http.MethodGet, route.URI, nil)
		handler.Respond(web.NewRequest(req))
	}

	// Load this test package so the resolver inspects the exact AST of the
	// compiled probe functions.
	fset := token.NewFileSet()
	loaded, err := packages.Load(&packages.Config{
		Fset:  fset,
		Tests: true,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports |
			packages.NeedTypes | packages.NeedTypesSizes | packages.NeedSyntax | packages.NeedTypesInfo | packages.NeedModule,
	}, ".")
	if err != nil {
		t.Fatal(err)
	}

	g := &generator{
		fset:              fset,
		pkgs:              map[string]*packages.Package{},
		funcs:             map[*types.Func]funcDecl{},
		instances:         map[*types.Func][][]types.Type{},
		registrations:     map[*types.Func][]registration{},
		closureRegs:       map[*types.Func][]closureReg{},
		docs:              map[token.Pos]string{},
		vars:              map[*types.Var]varDecl{},
		changed:           map[*types.Var]bool{},
		directives:        map[token.Pos][]*directive{},
		packageDirectives: map[*packages.Package]map[token.Pos][]*directive{},
		warned:            map[Warning]bool{},
	}
	var testPkg *packages.Package
	for _, pkg := range loaded {
		if pkg.Types == nil || pkg.TypesInfo == nil || !strings.HasSuffix(pkg.ID, ".test]") {
			continue
		}
		if pkg.Name == "generator" {
			testPkg = pkg
			break
		}
	}
	if testPkg == nil {
		t.Fatal("failed to load test-augmented generator package")
	}
	g.pkgs[testPkg.PkgPath] = testPkg
	for _, file := range testPkg.Syntax {
		g.index(testPkg, file)
	}

	refusedHandlers := map[string]bool{
		"/inside-range": true,
		"/dead-ambig":   true,
		"/dead-else":    true,
		"/dead-and":     true,
		"/dead-switch":  true,
		"/dead-for":     true,
		"/init-var":     true,
		"/init-fn":      true,
		"/decorator":    true,
	}
	refusedMiddleware := map[string]bool{
		"/dead-mw-ambig": true,
		"/wrap-mw":       true,
	}

	checked := 0
	for _, route := range routes {
		if l, ok := locs["h:"+route.URI]; ok {
			checked++
			if l.line == 0 {
				t.Fatalf("handler for %s never ran (rtName=%s)", route.URI, route.Handler)
			}
			fn, cl, _, why, isClosure := g.handler(route, http.MethodGet)
			switch {
			case route.URI == "/method-func1":
				if fn == nil || cl != nil || isClosure || why != "" {
					t.Errorf("%s (%s): got fn=%v cl=%v isClosure=%v why=%q, want named method", route.URI, route.Handler, fn, cl, isClosure, why)
					continue
				}
				pos := fset.Position(fn.Pos())
				if filepath.Base(pos.Filename) != filepath.Base(l.file) || pos.Line != l.line {
					t.Errorf("%s (%s): resolved to %s:%d, runtime FileLine is %s:%d", route.URI, route.Handler, pos.Filename, pos.Line, l.file, l.line)
				}
				if route.URI == "/grp/inline" || route.URI == "/noinline/inline" || route.URI == "/noinline/inlined-factory" || route.URI == "/noinline/generic-method" {
					t.Logf("%s -> %s (line %d)", route.URI, route.Handler, pos.Line)
				}
			case refusedHandlers[route.URI]:
				if cl != nil || fn != nil || why == "" {
					t.Errorf("%s (%s): resolved to fn=%v cl=%v why=%q, want refusal with warning", route.URI, route.Handler, fn, cl, why)
				}
			default:
				if cl == nil || why != "" {
					t.Errorf("%s (%s): failed to resolve (why=%q), runtime FileLine is %s:%d", route.URI, route.Handler, why, l.file, l.line)
					continue
				}
				pos := fset.Position(cl.lit.Pos())
				if filepath.Base(pos.Filename) != filepath.Base(l.file) || pos.Line != l.line {
					t.Errorf("%s (%s): resolved to %s:%d, runtime FileLine is %s:%d", route.URI, route.Handler, pos.Filename, pos.Line, l.file, l.line)
				}
				if route.URI == "/grp/inline" || route.URI == "/noinline/inline" || route.URI == "/noinline/inlined-factory" || route.URI == "/noinline/generic-method" {
					t.Logf("%s -> %s (line %d)", route.URI, route.Handler, pos.Line)
				}
			}
		}

		if l, ok := locs["m:"+route.URI]; ok {
			checked++
			if l.line == 0 {
				t.Fatalf("middleware for %s never ran (middleware=%v)", route.URI, route.Middleware)
			}
			if len(route.Middleware) == 0 {
				t.Fatalf("route %s has no middleware in route table", route.URI)
			}
			mwName := middlewareName(route.Middleware[len(route.Middleware)-1])
			fn, cl, _, _, why := g.middlewareFunc(mwName)
			if refusedMiddleware[route.URI] {
				if cl != nil || fn != nil || why == "" {
					t.Errorf("middleware on %s (%s): got fn=%v cl=%v why=%q, want refusal with warning", route.URI, mwName, fn, cl, why)
				}
				continue
			}
			if cl == nil || why != "" {
				t.Errorf("middleware on %s (%s): failed to resolve (why=%q), runtime FileLine is %s:%d", route.URI, mwName, why, l.file, l.line)
				continue
			}
			pos := fset.Position(cl.lit.Pos())
			if filepath.Base(pos.Filename) != filepath.Base(l.file) || pos.Line != l.line {
				t.Errorf("middleware on %s (%s): resolved to %s:%d, runtime FileLine is %s:%d", route.URI, mwName, pos.Filename, pos.Line, l.file, l.line)
			}
		}
	}

	if checked != len(locs) {
		t.Fatalf("checked %d probes, registered %d", checked, len(locs))
	}
	t.Logf("verified %d live compiler closure probes (%s)", checked, runtime.Version())
}

func TestClosureCanaryPassesOnActiveToolchain(t *testing.T) {
	if !checkClosureCanary() {
		t.Fatalf("closure canary failed on %s", runtime.Version())
	}
}

func TestClosureCanaryMismatchDisablesClosureResolutionAndWarnsOnce(t *testing.T) {
	orig := closureCanary
	closureCanary = func() bool { return false }
	t.Cleanup(func() { closureCanary = orig })

	result, err := Generate(Config{Dir: Fixture(t, "app")}, []web.Route{
		{URI: "/api/health", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.health", JSON: true},
		{URI: "/api/ping", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.API.func1", JSON: true},
		{URI: "/api/status", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/closures.MakeStatus.func1", JSON: true},
		{
			URI: "/api/limited", Name: "limited", Methods: []string{"GET", "HEAD"},
			Handler:    "fixture/handlers/flow.Show",
			Middleware: []string{"fixture/middleware.Limit.func1"},
			JSON:       true,
		},
		// A real method named func1 still works even with closure resolution off.
		{URI: "/api/real-func1", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/closures.(*NamedFunc1).func1-fm", JSON: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Only ONE warning for the entire run, naming runtime.Version().
	if len(result.Warnings) != 1 {
		t.Fatalf("got %d warnings, want 1:\n%v", len(result.Warnings), result.Warnings)
	}
	if !strings.Contains(result.Warnings[0].Message, runtime.Version()) {
		t.Errorf("canary warning %q doesn't name %s", result.Warnings[0].Message, runtime.Version())
	}

	// Both closure handlers stayed undocumented (default response only).
	for _, path := range []string{"/api/ping", "/api/status"} {
		item, ok := result.Document.Paths.Get(path)
		if !ok || item.Get == nil {
			t.Fatalf("missing GET %s", path)
		}
		if _, ok := item.Get.Responses.Get("default"); !ok {
			t.Errorf("GET %s should stay undocumented when canary fails", path)
		}
		if _, ok := item.Get.Responses.Get("200"); ok {
			t.Errorf("GET %s should not document 200 when canary fails", path)
		}
	}

	// Closure middleware was skipped (429 absent), while its named handler
	// still documented 200.
	limited, _ := result.Document.Paths.Get("/api/limited")
	if _, ok := limited.Get.Responses.Get("200"); !ok {
		t.Errorf("GET /api/limited lost its named handler's 200")
	}
	if _, ok := limited.Get.Responses.Get("429"); ok {
		t.Errorf("GET /api/limited should not document closure middleware's 429 when canary fails")
	}

	// Named handlers (including a real method named func1) stay documented.
	for _, path := range []string{"/api/health", "/api/real-func1"} {
		item, _ := result.Document.Paths.Get(path)
		if _, ok := item.Get.Responses.Get("200"); !ok {
			t.Errorf("named handler GET %s lost its 200 when canary failed", path)
		}
	}
}

// An application without closures has nothing the canary protects, so a
// future Go release that renames closures mustn't warn there (and fail
// --strict).
func TestClosureCanaryMismatchIsSilentWithoutClosures(t *testing.T) {
	orig := closureCanary
	closureCanary = func() bool { return false }
	t.Cleanup(func() { closureCanary = orig })

	result, err := Generate(Config{Dir: Fixture(t, "app")}, []web.Route{
		{URI: "/api/health", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.health", JSON: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("got warnings for an application without closures:\n%v", result.Warnings)
	}
}
