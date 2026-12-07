package generator_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

func TestInlineClosureMiddlewareAndHeaderLayering(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/inline-mw", "fixture/routes.RegisterClosures.func2", "fixture/routes.RegisterClosures.func1"),
	)

	equal(t, "statuses", doc.statuses("/api/inline-mw", "get"), []string{"200", "400"})
	equal(t, "200 body", doc.at("paths", "/api/inline-mw", "get", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/Status")
	equal(t, "400 description", doc.at("paths", "/api/inline-mw", "get", "responses", "400", "description"), "Missing X-Inline header.")
	// Header set on next(r) appears on the handler's 200 and stays off the
	// middleware's own 400.
	equal(t, "200 headers", doc.at("paths", "/api/inline-mw", "get", "responses", "200", "headers"), map[string]any{"X-Inline": text(true, "ok")})
	equal(t, "400 headers", doc.at("paths", "/api/inline-mw", "get", "responses", "400", "headers"), nil)
	equal(t, "operationId", doc.at("paths", "/api/inline-mw", "get", "operationId"), nil)
	doc.wantWarnings()
}

func TestMiddlewareFactoryWithDirectivesAndPackageVarHoldingFactoryResult(t *testing.T) {
	const show = "fixture/handlers/flow.Show"
	// RequireTeam("ops") stored in package var Ops still has runtime name
	// RequireTeam.func1 (or RequireTeam.1 when inlined inside a Group).
	doc := documentOf(t, generator.Config{},
		named("team.a", get("/api/team/a", show, "fixture/middleware.RequireTeam.func1")),
		named("team.b", get("/api/team/b", show, "fixture/middleware.RequireTeam.1")),
	)

	for _, path := range []string{"/api/team/a", "/api/team/b"} {
		equal(t, path+" statuses", doc.statuses(path, "get"), []string{"200", "402", "403"})
		equal(t, path+" 402 description", doc.at("paths", path, "get", "responses", "402", "description"), "The team's billing account is past due.")
		equal(t, path+" 403 description", doc.at("paths", path, "get", "responses", "403", "description"), "Wrong team.")
		// Captured non-constant team produces a string header with no examples.
		equal(t, path+" 200 headers", doc.at("paths", path, "get", "responses", "200", "headers"), map[string]any{
			"X-Team":       text(true),
			"X-Team-Scope": map[string]any{"description": "The team scope checked for the request.", "schema": map[string]any{"type": "string"}},
		})
		// Passing headers stay off the middleware's own 403 and 402.
		equal(t, path+" 403 headers", doc.at("paths", path, "get", "responses", "403", "headers"), nil)
		equal(t, path+" 402 headers", doc.at("paths", path, "get", "responses", "402", "headers"), nil)
	}
	doc.wantWarnings()
}

func TestClosuresInsideGroupCallbacks(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		// Both bare-digit and .funcN nested spellings resolve identically.
		get("/api/grouped/status", "fixture/routes.RegisterClosures.func3.1"),
		named("grouped.alt", get("/api/grouped/status", "fixture/routes.RegisterClosures.func3.func1")),
		get("/api/grouped/deep/leaf", "fixture/routes.RegisterClosures.func3.2.1"),
	)

	equal(t, "grouped status", doc.at("paths", "/api/grouped/status", "get", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/Status")
	equal(t, "deep leaf", doc.at("paths", "/api/grouped/deep/leaf", "get", "responses", "200", "content", "text/plain", "schema"), map[string]any{"type": "string"})
	equal(t, "unnamed closure operationId", doc.at("paths", "/api/grouped/deep/leaf", "get", "operationId"), nil)
	doc.wantWarnings()
}

func TestHandlerFactoriesDirectivesCoverageAndInlineFormRules(t *testing.T) {
	dir := generator.Fixture(t, "app")
	routeList := []web.Route{
		get("/api/closures/status", "fixture/handlers/closures.MakeStatus.func1"),
		named("status.named", get("/api/closures/announced", "fixture/handlers/closures.MakeAnnounced.func1")),
		get("/api/closures/hidden", "fixture/handlers/closures.MakeHidden.func1"),
		post("/api/closures/note", "fixture/handlers/closures.MakeInlineForm.func1"),
		get("/api/closures/method", "fixture/handlers/closures.(*FactoryMethod).Make.func1"),
		get("/api/closures/method-inlined", "fixture/handlers/closures.(*FactoryMethod).Make.1"),
	}
	result, err := generator.Generate(withDefaults(generator.Config{Dir: dir}), routeList)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", result.Warnings)
	}

	doc := documentOf(t, generator.Config{}, routeList...)

	// Plain doc comment on MakeStatus is never read as summary or description.
	equal(t, "MakeStatus summary", doc.at("paths", "/api/closures/status", "get", "summary"), nil)
	equal(t, "MakeStatus description", doc.at("paths", "/api/closures/status", "get", "description"), nil)
	equal(t, "MakeStatus 200", doc.at("paths", "/api/closures/status", "get", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/Status")
	equal(t, "MakeStatus operationId", doc.at("paths", "/api/closures/status", "get", "operationId"), nil)

	// Factory directives supply summary, description, tag, response, header, deprecation.
	equal(t, "MakeAnnounced operationId", doc.at("paths", "/api/closures/announced", "get", "operationId"), "status.named")
	equal(t, "MakeAnnounced summary", doc.at("paths", "/api/closures/announced", "get", "summary"), "Check the service status")
	equal(t, "MakeAnnounced description", doc.at("paths", "/api/closures/announced", "get", "description"), "Reports whether the service is ready.\n\nDeprecated: Use /api/v2/status.")
	equal(t, "MakeAnnounced deprecated", doc.at("paths", "/api/closures/announced", "get", "deprecated"), true)
	equal(t, "MakeAnnounced tags", doc.at("paths", "/api/closures/announced", "get", "tags"), []string{"Status"})
	equal(t, "MakeAnnounced statuses", doc.statuses("/api/closures/announced", "get"), []string{"200", "503"})
	equal(t, "MakeAnnounced 503", doc.at("paths", "/api/closures/announced", "get", "responses", "503", "description"), "The service is starting up.")
	equal(t, "MakeAnnounced 200 header", doc.at("paths", "/api/closures/announced", "get", "responses", "200", "headers", "X-Ready-Mode", "description"), "The readiness mode.")

	// Hidden factory is omitted.
	equal(t, "MakeHidden path", doc.at("paths", "/api/closures/hidden"), nil)

	// Named form validated with rule.Field inside a closure is inlined rather
	// than inventing a bogus component name from the enclosing function.
	equal(t, "MakeInlineForm statuses", doc.statuses("/api/closures/note", "post"), []string{"204", "422"})
	equal(t, "MakeInlineForm body type", doc.at("paths", "/api/closures/note", "post", "requestBody", "content", "application/json", "schema", "type"), "object")
	equal(t, "MakeInlineForm body required", doc.at("paths", "/api/closures/note", "post", "requestBody", "content", "application/json", "schema", "required"), []string{"body"})
	equal(t, "no synthetic NoteForm component", doc.schema("NoteFormMakeInlineForm"), nil)

	// Method factories resolve with both .func1 and bare .1 spellings.
	equal(t, "method factory 200", doc.at("paths", "/api/closures/method", "get", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/Status")
	equal(t, "inlined method factory 200", doc.at("paths", "/api/closures/method-inlined", "get", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/Status")

	// Coverage: 5 visible operations, only MakeAnnounced has //openapi:summary.
	equal(t, "operations", result.Coverage.Operations, 5)
	equal(t, "summarized", result.Coverage.Summarized, 1)
	if len(result.Coverage.Undocumented) != 4 {
		t.Fatalf("undocumented = %+v, want 4 entries", result.Coverage.Undocumented)
	}
	if !strings.HasPrefix(result.Coverage.Undocumented[0].Pos, "handlers/closures/closures.go:") {
		t.Errorf("undocumented pos = %q, want literal position in closures.go", result.Coverage.Undocumented[0].Pos)
	}
}

func TestGenericFactoriesMatchedFallbackAndUnusedTypeParam(t *testing.T) {
	product := map[string]any{"$ref": "#/components/schemas/Product"}
	order := map[string]any{"$ref": "#/components/schemas/Order"}
	products := map[string]any{"type": "array", "items": product}
	orders := map[string]any{"type": "array", "items": order}
	openList := map[string]any{"type": "array", "items": map[string]any{}}

	doc := documentOf(t, generator.Config{},
		// Matched generic handler factories.
		get("/api/closures/products", "fixture/handlers/closures.ListOf[...].func1"),
		get("/api/closures/orders", "fixture/handlers/closures.ListOf[...].func1"),
		// Single-instance generic handler factory.
		get("/api/closures/single", "fixture/handlers/closures.SingleOf[...].func1"),
		// Generic receiver method factory matched per route (with slash inside type args!).
		get("/api/closures/shelf/product", "fixture/handlers/closures.(*Shelf[fixture/handlers/generics.Product]).Make.func1"),
		get("/api/closures/shelf/order", "fixture/handlers/closures.(*Shelf[fixture/handlers/generics.Order]).Make.1"),
		// Unmatched generic factory whose closure doesn't use T: no warning.
		get("/api/closures/empty-dynamic", "fixture/handlers/closures.EmptyOf[...].func1"),
		// Generic middleware factory emitting only 404 (slash inside type args): no warning.
		get("/api/closures/with-model", "fixture/handlers/flow.Show", "fixture/middleware.LoadModel[fixture/models.User].func1"),
		// Unmatched generic factory whose closure uses T: constraint fallback + warning.
		get("/api/closures/list-dynamic", "fixture/handlers/closures.ListOf[...].func1"),
	)

	equal(t, "ListOf[Product]", answerOf(doc, "/api/closures/products"), products)
	equal(t, "ListOf[Order]", answerOf(doc, "/api/closures/orders"), orders)
	equal(t, "SingleOf[Product]", answerOf(doc, "/api/closures/single"), product)
	equal(t, "Shelf[Product].Make", answerOf(doc, "/api/closures/shelf/product"), product)
	equal(t, "Shelf[Order].Make", answerOf(doc, "/api/closures/shelf/order"), order)
	equal(t, "EmptyOf statuses", doc.statuses("/api/closures/empty-dynamic", "get"), []string{"204"})
	equal(t, "LoadModel statuses", doc.statuses("/api/closures/with-model", "get"), []string{"200", "404"})
	equal(t, "ListOf fallback", answerOf(doc, "/api/closures/list-dynamic"), openList)

	doc.wantWarnings("handlers/closures/closures.go:77: GET /api/closures/list-dynamic: the handler closures.ListOf has type parameters, and the application uses it as ListOf[Product] and ListOf[Order]")
}

func TestHonestyDoubtfulAmbiguousAndSettledByRegistration(t *testing.T) {
	// Ambiguous unregistered handlers after dead code: refused, competing
	// responses (402, 409, 418) all absent.
	ambig := documentOf(t, generator.Config{},
		get("/api/ambig/first", "fixture/handlers/closures.AmbiguousHandlers.func1"),
		get("/api/ambig/second", "fixture/handlers/closures.AmbiguousHandlers.func2"),
		get("/api/ambig/return", "fixture/handlers/closures.DeadAfterReturn.func1"),
		get("/api/ambig/panic", "fixture/handlers/closures.DeadAfterPanic.func1"),
		get("/api/ambig/goto", "fixture/handlers/closures.DeadAfterGoto.func1"),
		get("/api/ambig/break", "fixture/handlers/closures.DeadAfterBreak.func2"),
		get("/api/ambig/continue", "fixture/handlers/closures.DeadAfterContinue.func2"),
	)
	for _, path := range []string{"/api/ambig/first", "/api/ambig/second", "/api/ambig/return", "/api/ambig/panic", "/api/ambig/goto", "/api/ambig/break", "/api/ambig/continue"} {
		equal(t, path+" statuses", ambig.statuses(path, "get"), []string{"default"})
	}
	ambig.wantWarnings(
		"handlers/closures/closures.go:120: GET /api/ambig/first: the handler fixture/handlers/closures.AmbiguousHandlers.func1 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
		"handlers/closures/closures.go:120: GET /api/ambig/second: the handler fixture/handlers/closures.AmbiguousHandlers.func2 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
		"handlers/closures/closures.go:143: GET /api/ambig/return: the handler fixture/handlers/closures.DeadAfterReturn.func1 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
		"handlers/closures/closures.go:152: GET /api/ambig/panic: the handler fixture/handlers/closures.DeadAfterPanic.func1 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
		"handlers/closures/closures.go:161: GET /api/ambig/goto: the handler fixture/handlers/closures.DeadAfterGoto.func1 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
		"handlers/closures/closures.go:171: GET /api/ambig/break: the handler fixture/handlers/closures.DeadAfterBreak.func2 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
		"handlers/closures/closures.go:180: GET /api/ambig/continue: the handler fixture/handlers/closures.DeadAfterContinue.func2 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
	)

	// Ambiguous middleware after dead code: refused, competing statuses absent.
	ambigMW := documentOf(t, generator.Config{},
		get("/api/ambig/mw", "fixture/handlers/flow.Show", "fixture/middleware.AmbiguousMiddleware.func1"),
	)
	equal(t, "ambig mw statuses", ambigMW.statuses("/api/ambig/mw", "get"), []string{"200"})
	ambigMW.wantWarnings(
		"middleware/closures.go:43: GET /api/ambig/mw: the middleware fixture/middleware.AmbiguousMiddleware.func1 couldn't be read (dead code or a constant condition before it makes its number uncertain)",
	)

	// Same doubtful shape, but handlers are directly registered on the router:
	// registration settles each route cleanly and excludes the dead 418.
	settled := documentOf(t, generator.Config{},
		get("/api/settled/first", "fixture/routes.SettledByRegistration.func1"),
		get("/api/settled/second", "fixture/routes.SettledByRegistration.func2"),
	)
	equal(t, "settled first statuses", settled.statuses("/api/settled/first", "get"), []string{"402", "default"})
	equal(t, "settled second statuses", settled.statuses("/api/settled/second", "get"), []string{"409", "default"})
	// Neither gets the dead 418 or the other sibling's status; only the
	// expected "no successful response" warning is emitted (no closure warning).
	settled.wantWarnings(
		"-: GET /api/settled/first: no response could be read from the handler: its successful response is undocumented",
		"-: GET /api/settled/second: no response could be read from the handler: its successful response is undocumented",
	)
}

func TestHonestyRefusedClosuresAndRealMethodNamedFunc1(t *testing.T) {
	cases := []struct {
		name     string
		route    web.Route
		statuses []string
		wantWarn string
		wantOpID any
	}{
		{
			name:     "registration disagrees on sibling ordinal",
			route:    get("/api/disagree/alpha", "fixture/routes.DisagreeingRegistrations.func2"),
			statuses: []string{"default"},
			wantWarn: "routes/closures.go:74: GET /api/disagree/alpha: the handler fixture/routes.DisagreeingRegistrations.func2 couldn't be read (it doesn't match the route's registration in the source)",
		},
		{
			name:     "registration disagrees on path",
			route:    get("/api/disagree/other", "fixture/routes.DisagreeingRegistrations.func1"),
			statuses: []string{"default"},
			wantWarn: "routes/closures.go:74: GET /api/disagree/other: the handler fixture/routes.DisagreeingRegistrations.func1 couldn't be read (it doesn't match the route's registration in the source)",
		},
		{
			name:     "registration disagrees on method",
			route:    get("/api/disagree/beta", "fixture/routes.DisagreeingRegistrations.func2"),
			statuses: []string{"default"},
			wantWarn: "routes/closures.go:74: GET /api/disagree/beta: the handler fixture/routes.DisagreeingRegistrations.func2 couldn't be read (it doesn't match the route's registration in the source)",
		},
		{
			name:     "package var init.func1",
			route:    get("/api/init/var", "fixture/routes.init.func1"),
			statuses: []string{"default"},
			wantWarn: "-: GET /api/init/var: the handler fixture/routes.init.func1 couldn't be read (it is a closure in a package-level variable, whose number shifts across files)",
		},
		{
			name:     "func init() init.0.func1",
			route:    get("/api/init/fn", "fixture/routes.init.0.func1"),
			statuses: []string{"default"},
			wantWarn: "-: GET /api/init/fn: the handler fixture/routes.init.0.func1 couldn't be read (it is a closure in an init function, whose number shifts across files)",
		},
		{
			name:     "range-over-func closure",
			route:    get("/api/range", "fixture/routes.API-range1.func1"),
			statuses: []string{"default"},
			wantWarn: "routes/api.go:10: GET /api/range: the handler fixture/routes.API-range1.func1 couldn't be read (it is a closure inside a range-over-function loop)",
		},
		{
			name:     "gowrap wrapper",
			route:    get("/api/gowrap", "fixture/routes.API.gowrap1"),
			statuses: []string{"default"},
			wantWarn: "routes/api.go:10: GET /api/gowrap: the handler fixture/routes.API.gowrap1 couldn't be read (it is a compiler-generated gowrap wrapper)",
		},
		{
			name:     "deferwrap wrapper",
			route:    get("/api/deferwrap", "fixture/routes.API.deferwrap1"),
			statuses: []string{"default"},
			wantWarn: "routes/api.go:10: GET /api/deferwrap: the handler fixture/routes.API.deferwrap1 couldn't be read (it is a compiler-generated deferwrap wrapper)",
		},
		{
			name:     "wrong signature handler",
			route:    get("/api/wrong-type", "fixture/handlers/closures.WrongShape.func1"),
			statuses: []string{"default"},
			wantWarn: "handlers/closures/closures.go:137: GET /api/wrong-type: the handler fixture/handlers/closures.WrongShape.func1 couldn't be read (the matching closure doesn't have a handler's signature)",
		},
		{
			name:     "wrong signature middleware (non-web.Next 2-arg)",
			route:    get("/api/wrong-mw", "fixture/handlers/flow.Show", "fixture/middleware.NonMiddlewareHelper.func1"),
			statuses: []string{"200"},
			wantWarn: "middleware/closures.go:69: GET /api/wrong-mw: the middleware fixture/middleware.NonMiddlewareHelper.func1 couldn't be read (the matching closure doesn't have a middleware's signature)",
			wantOpID: "flow.show",
		},
		{
			name:     "web.WrapMiddleware closure",
			route:    get("/api/wrap-mw", "fixture/handlers/flow.Show", "fixture/middleware.WrappedStandard.func1"),
			statuses: []string{"200"},
			wantWarn: "middleware/closures.go:61: GET /api/wrap-mw: the middleware fixture/middleware.WrappedStandard.func1 couldn't be read (the matching closure doesn't have a middleware's signature)",
			wantOpID: "flow.show",
		},
		{
			name:     "handler decorator",
			route:    get("/api/decorated", "fixture/handlers/closures.Wrap.func1"),
			statuses: []string{"default"},
			wantWarn: "handlers/closures/closures.go:108: GET /api/decorated: the handler fixture/handlers/closures.Wrap.func1 couldn't be read (several routes can share one closure returned by a function that takes a handler)",
		},
		{
			name:     "out-of-range ordinal",
			route:    get("/api/oor", "fixture/routes.API.func99"),
			statuses: []string{"default"},
			wantWarn: "routes/api.go:10: GET /api/oor: the handler fixture/routes.API.func99 couldn't be read (it doesn't match any closure in the source)",
		},
		{
			name:     "malformed tail (func0)",
			route:    get("/api/bad-zero", "fixture/routes.API.func0"),
			statuses: []string{"default"},
			wantWarn: "routes/api.go:10: GET /api/bad-zero: the handler fixture/routes.API.func0 couldn't be read (its closure name doesn't match the expected format)",
		},
		{
			name:     "malformed tail (non-numeric)",
			route:    get("/api/bad-tail", "fixture/routes.API.func1.bogus"),
			statuses: []string{"default"},
			wantWarn: "routes/api.go:10: GET /api/bad-tail: the handler fixture/routes.API.func1.bogus couldn't be read (its closure name doesn't match the expected format)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := documentOf(t, generator.Config{}, tc.route)
			equal(t, "statuses", doc.statuses(tc.route.URI, "get"), tc.statuses)
			equal(t, "operationId", doc.at("paths", tc.route.URI, "get", "operationId"), tc.wantOpID)
			doc.wantWarnings(tc.wantWarn)
		})
	}

	// A real method literally named func1 stays a named method (handler and middleware).
	doc := documentOf(t, generator.Config{},
		get("/api/real-func1", "fixture/handlers/closures.(*NamedFunc1).func1-fm", "fixture/middleware.(*NamedFunc1MW).func1-fm"),
	)
	equal(t, "real func1 statuses", doc.statuses("/api/real-func1", "get"), []string{"200", "401"})
	equal(t, "real func1 operationId", doc.at("paths", "/api/real-func1", "get", "operationId"), "closures.namedFunc1.func1")
	equal(t, "real func1 summary", doc.at("paths", "/api/real-func1", "get", "summary"), "Answers with a status as an ordinary method, not a closure")
	doc.wantWarnings()
}

func TestFactoryDirectiveRulesAndInlineMisplacedDiagnostics(t *testing.T) {
	// Build a minimal self-contained Go module using the fixture's go.mod
	// requirements so invalid directives don't pollute testdata/app or misuse.
	appDir := generator.Fixture(t, "app")
	root := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(appDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files := map[string]string{
		"hiddenpkg/hidden.go": `// Package hiddenpkg hides every operation in it.
//
//openapi:hide
package hiddenpkg

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func Mount(route *routing.Router) {
	route.Get("/secret-inline", func(r *web.Request) *web.Response {
		return web.NoContent()
	})
}
`,
		"bad/bad.go": `package bad

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Quota is a struct middleware, not a closure factory.
type Quota struct{}

func (Quota) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r)
}

// NewQuota returns a struct middleware with no closure literal.
//
//openapi:response 429 "Over quota."
func NewQuota() Quota {
	return Quota{}
}

// NewQuotaInterface returns web.Middleware without a closure literal.
//
//openapi:response 429 "Over quota."
func NewQuotaInterface() web.Middleware {
	return Quota{}
}

// BadMiddlewareFactory puts a handler-only directive on a middleware factory.
//
//openapi:summary Not allowed on a middleware factory
func BadMiddlewareFactory() web.MiddlewareFunc {
	return func(r *web.Request, next web.Next) *web.Response {
		return next(r)
	}
}

// InlineDetached has a directive inside the body above an inline closure.
func InlineDetached(route *routing.Router) {
	//openapi:summary Inline closures take no directives
	route.Get("/detached-inline", func(r *web.Request) *web.Response {
		return web.NoContent()
	})
}
`,
	}
	for rel, content := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	doc := documentIn(t, root, generator.Config{},
		get("/api/secret-inline", "fixture/hiddenpkg.Mount.func1"),
		get("/api/detached-inline", "fixture/bad.InlineDetached.func1"),
	)

	// Package-level //openapi:hide hides inline closures in that package.
	equal(t, "hidden package inline closure", doc.at("paths", "/api/secret-inline"), nil)
	// The detached inline closure still resolves its 204, keeps no summary,
	// and reports the misplaced directive.
	equal(t, "detached inline statuses", doc.statuses("/api/detached-inline", "get"), []string{"204"})
	equal(t, "detached inline summary", doc.at("paths", "/api/detached-inline", "get", "summary"), nil)

	doc.wantWarnings(
		"bad/bad.go:17: NewQuota can't be a route's handler, so //openapi:response has no effect",
		"bad/bad.go:24: NewQuotaInterface can't be a route's handler, so //openapi:response has no effect",
		"bad/bad.go:31: BadMiddlewareFactory is a middleware, which takes //openapi:response and //openapi:header alone: //openapi:summary has no effect",
		"bad/bad.go:40: //openapi:summary isn't in the doc comment of a handler",
	)
}
