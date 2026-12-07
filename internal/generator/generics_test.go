package generator_test

import (
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// generic are the routes of the fixture's handlers that have type
// parameters, as the route table names them: without their type
// arguments, whatever those are.
var generic = []web.Route{
	get("/api/lists", "fixture/handlers/generics.List[...]"),
	named("many.products", get("/api/many/products", "fixture/handlers/generics.Many[...]")),
	named("many.orders", get("/api/many/orders", "fixture/handlers/generics.Many[...]")),
	named("either.product", get("/api/either/product", "fixture/handlers/generics.Either[...]")),
	named("either.order", get("/api/either/order", "fixture/handlers/generics.Either[...]")),
	get("/api/unused", "fixture/handlers/generics.Unused[...]"),
	get("/api/hidden", "fixture/handlers/generics.Hidden[...]"),
	get("/api/boxes", "fixture/handlers/generics.Box[...].Show-fm"),
	get("/api/boxes/all", "fixture/handlers/generics.(*Box[...]).Open-fm"),
	named("crates.product", get("/api/crates/product", "fixture/handlers/generics.Crate[...].Show-fm")),
	named("crates.order", get("/api/crates/order", "fixture/handlers/generics.Crate[...].Show-fm")),
	named("crates.open.product", get("/api/crates/open/product", "fixture/handlers/generics.(*Crate[...]).Open-fm")),
	named("crates.open.order", get("/api/crates/open/order", "fixture/handlers/generics.(*Crate[...]).Open-fm")),
}

// A handler with type parameters is found by its name without the type
// arguments, which the route table doesn't have, and is documented as any
// other: its summary, its operation's name, and its directives.
func TestAGenericHandlerIsFoundWithoutItsTypeArguments(t *testing.T) {
	doc := documentOf(t, generator.Config{}, generic...)

	equal(t, "a generic function's operation ID", doc.at("paths", "/api/lists", "get", "operationId"), "generics.list")
	equal(t, "a generic type's method's operation ID", doc.at("paths", "/api/boxes", "get", "operationId"), "generics.box.show")
	equal(t, "a generic type's pointer method's operation ID", doc.at("paths", "/api/boxes/all", "get", "operationId"), "generics.box.open")
	equal(t, "a generic function's summary", doc.at("paths", "/api/lists", "get", "summary"), "Answers with a list of any one type")
	equal(t, "a generic type's method's summary", doc.at("paths", "/api/boxes", "get", "summary"), "Answers with the box's value")
	equal(t, "a hidden generic handler's path", doc.at("paths", "/api/hidden"), nil)

	// An unmatched closure in a generic function keeps no operation ID and
	// is reported at the function that declares it.
	doc = documentOf(t, generator.Config{}, get("/api/inline", "fixture/handlers/generics.List[...].func1"))
	equal(t, "a closure's operation ID", doc.at("paths", "/api/inline", "get", "operationId"), nil)
	doc.wantWarnings("handlers/generics/generics.go:23: GET /api/inline: the handler fixture/handlers/generics.List[...].func1 couldn't be read (it doesn't match any closure in the source)")
}

// The route table doesn't say which types a route's handler has. When the
// application uses the handler with one list of them and no other, those
// are the ones.
func TestAGenericHandlerUsedWithOneTypeIsDocumentedWithIt(t *testing.T) {
	doc := documentOf(t, generator.Config{}, generic...)
	product := map[string]any{"$ref": "#/components/schemas/Product"}
	products := map[string]any{"type": "array", "items": product}

	equal(t, "a function's response", answerOf(doc, "/api/lists"), products)
	equal(t, "a method's response", answerOf(doc, "/api/boxes"), product)
	equal(t, "a pointer method's response", answerOf(doc, "/api/boxes/all"), products)
	for _, path := range []string{"/api/lists", "/api/boxes", "/api/boxes/all"} {
		if doc.warned("GET " + path + ":") {
			t.Errorf("%s has a warning:\n%v", path, doc.warnings)
		}
	}
}

// A generic handler registered with several lists of types is matched to
// each route by its HTTP method and the path the source shows.
func TestAGenericHandlerUsedWithSeveralTypesResolvesPerRoute(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		named("many.products", get("/api/many/products", "fixture/handlers/generics.Many[...]")),
		named("many.orders", get("/api/many/orders", "fixture/handlers/generics.Many[...]")),
		named("either.product", get("/api/either/product", "fixture/handlers/generics.Either[...]")),
		named("either.order", get("/api/either/order", "fixture/handlers/generics.Either[...]")),
		named("crates.product", get("/api/crates/product", "fixture/handlers/generics.Crate[...].Show-fm")),
		named("crates.order", get("/api/crates/order", "fixture/handlers/generics.Crate[...].Show-fm")),
		named("crates.open.product", get("/api/crates/open/product", "fixture/handlers/generics.(*Crate[...]).Open-fm")),
		named("crates.open.order", get("/api/crates/open/order", "fixture/handlers/generics.(*Crate[...]).Open-fm")),
	)
	product := map[string]any{"$ref": "#/components/schemas/Product"}
	order := map[string]any{"$ref": "#/components/schemas/Order"}
	products := map[string]any{"type": "array", "items": product}
	orders := map[string]any{"type": "array", "items": order}

	equal(t, "Many[Product] response", answerOf(doc, "/api/many/products"), products)
	equal(t, "Many[Order] response", answerOf(doc, "/api/many/orders"), orders)
	equal(t, "Either[Product] response", answerOf(doc, "/api/either/product"), product)
	equal(t, "Either[Order] response", answerOf(doc, "/api/either/order"), order)
	equal(t, "Crate[Product].Show response", answerOf(doc, "/api/crates/product"), product)
	equal(t, "Crate[Order].Show response", answerOf(doc, "/api/crates/order"), order)
	equal(t, "(*Crate[Product]).Open response", answerOf(doc, "/api/crates/open/product"), products)
	equal(t, "(*Crate[Order]).Open response", answerOf(doc, "/api/crates/open/order"), orders)
	doc.wantWarnings()
}

// Match with constant methods resolves every method it lists, and another
// method on the same path resolves to its own types.
func TestAGenericHandlerMatchesRouteMatchMethods(t *testing.T) {
	many := "fixture/handlers/generics.Many[...]"
	doc := documentOf(t, generator.Config{},
		web.Route{URI: "/api/match", Name: "match.both", Methods: []string{"GET", "HEAD", "POST"}, Handler: many, JSON: true},
		web.Route{URI: "/api/match", Name: "match.put", Methods: []string{"PUT"}, Handler: many, JSON: true},
		web.Route{URI: "/api/match/lower", Name: "match.patch", Methods: []string{"PATCH"}, Handler: many, JSON: true},
	)
	products := map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Product"}}
	orders := map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Order"}}

	equal(t, "GET /api/match response", answerFor(doc, "/api/match", "get"), products)
	equal(t, "POST /api/match response", answerFor(doc, "/api/match", "post"), products)
	equal(t, "PUT /api/match response", answerFor(doc, "/api/match", "put"), orders)
	equal(t, "PATCH /api/match/lower response", answerFor(doc, "/api/match/lower", "patch"), orders)
	doc.wantWarnings()
}

// Constant Prefix chains, derived routers, and nested Group callbacks build
// the known path matched at a segment boundary.
func TestAGenericHandlerMatchesByPrefixAndGroup(t *testing.T) {
	many := "fixture/handlers/generics.Many[...]"
	doc := documentOf(t, generator.Config{},
		named("a.items", get("/api/a/items", many)),
		named("b.items", get("/api/b/items", many)),
		named("b.nested.items", get("/api/b/nested/items", many)),
		named("slashed.items", get("/api/slashed/items", many)),
		named("rootonly", get("/api/rootonly", many)),
		named("rebound", get("/api/reassigned/inner/rebound", many)),
		named("dup.same", get("/api/one/same", many)),
	)
	products := map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Product"}}
	orders := map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Order"}}

	equal(t, "Prefix(/a).Name(...).Group response", answerOf(doc, "/api/a/items"), products)
	equal(t, "Prefix(/b).Group response", answerOf(doc, "/api/b/items"), orders)
	equal(t, "nested Prefix(/nested).Group response", answerOf(doc, "/api/b/nested/items"), products)
	equal(t, "normalised slashes response", answerOf(doc, "/api/slashed/items"), products)
	equal(t, "Prefix joined with / response", answerOf(doc, "/api/rootonly"), products)
	equal(t, "reassigned Group parameter stops outward walk", answerOf(doc, "/api/reassigned/inner/rebound"), products)
	equal(t, "identical duplicate registrations resolve", answerOf(doc, "/api/one/same"), products)
	doc.wantWarnings()

	// Segment boundaries must hold ("/a/items" must not match "/api/xa/items"),
	// and a non-constant Prefix stops the outward walk so "/api/outer/stop"
	// matches both "/stop" (Product) and "/outer/stop" (Order).
	open := map[string]any{"type": "array", "items": map[string]any{}}
	manyWarn := "handlers/generics/generics.go:29: GET "
	boundary := documentOf(t, generator.Config{},
		named("xa.items", get("/api/xa/items", many)),
		named("outer.stop", get("/api/outer/stop", many)),
	)
	equal(t, "segment-boundary miss response", answerOf(boundary, "/api/xa/items"), open)
	equal(t, "non-constant prefix ambiguity response", answerOf(boundary, "/api/outer/stop"), open)
	boundary.wantWarnings(
		manyWarn+"/api/xa/items: the handler generics.Many has type parameters",
		manyWarn+"/api/outer/stop: the handler generics.Many has type parameters",
	)
}

// When no single list of type arguments matches — ambiguous paths,
// non-constant paths or methods, registrations through a helper or variable,
// or an unused handler — each type parameter falls back to its constraint
// with a warning.
func TestAnUnmatchedGenericHandlerFallsBackToItsConstraint(t *testing.T) {
	many := "fixture/handlers/generics.Many[...]"
	doc := documentOf(t, generator.Config{},
		named("first.shared", get("/api/first/shared", many)),
		named("second.shared", get("/api/second/shared", many)),
		named("dynamic.path", get("/api/dynamic", many)),
		named("dynamic.methods", get("/api/dynamic-methods", many)),
		named("via.helper", get("/api/via-helper", many)),
		named("via.var", get("/api/via-var", many)),
		get("/api/either", "fixture/handlers/generics.Either[...]"),
		get("/api/unused", "fixture/handlers/generics.Unused[...]"),
	)
	const file = "handlers/generics/generics.go"
	open := map[string]any{"type": "array", "items": map[string]any{}}
	instead := ", so T is documented by its constraint. Call it from a plain function for each route to document its types"

	for _, path := range []string{
		"/api/first/shared",
		"/api/second/shared",
		"/api/dynamic",
		"/api/dynamic-methods",
		"/api/via-helper",
		"/api/via-var",
		"/api/unused",
	} {
		equal(t, path+" response", answerOf(doc, path), open)
	}
	// The constraint Product | Order says that the value is one of two.
	equal(t, "a constrained function's response", answerOf(doc, "/api/either"), map[string]any{"oneOf": []any{
		map[string]any{"$ref": "#/components/schemas/Product"},
		map[string]any{"$ref": "#/components/schemas/Order"},
	}})

	manyWarn := ": the handler generics.Many has type parameters, and the application uses it as Many[Product] and Many[Order]: the route table doesn't say which this route has" + instead
	doc.wantWarnings(
		file+":29: GET /api/first/shared"+manyWarn,
		file+":29: GET /api/second/shared"+manyWarn,
		file+":29: GET /api/dynamic"+manyWarn,
		file+":29: GET /api/dynamic-methods"+manyWarn,
		file+":29: GET /api/via-helper"+manyWarn,
		file+":29: GET /api/via-var"+manyWarn,
		file+":35: GET /api/either: the handler generics.Either has type parameters, and the application uses it as Either[Product] and Either[Order]: the route table doesn't say which this route has"+instead,
		file+":41: GET /api/unused: the handler generics.Unused has type parameters, and the application's source never uses it with its type arguments"+instead,
	)
}

// A resolved route and an unresolved sibling of the same handler must stay
// independent in either route order, including deferred held-form schemas.
func TestResolvedAndUnresolvedSiblingGenericRoutesDoNotAffectEachOther(t *testing.T) {
	product := map[string]any{"$ref": "#/components/schemas/Product"}
	order := map[string]any{"$ref": "#/components/schemas/Order"}
	products := map[string]any{"type": "array", "items": product}
	open := map[string]any{"type": "array", "items": map[string]any{}}
	eitherOneOf := map[string]any{"oneOf": []any{product, order}}
	eitherAnyOf := map[string]any{"anyOf": []any{product, order}}

	for _, handlerCase := range []struct {
		name           string
		resolved       web.Route
		unresolved     web.Route
		resolvedName   string
		unresolvedName string
		check          func(t *testing.T, doc document)
	}{
		{
			name:           "Many",
			resolved:       named("many.products", get("/api/many/products", "fixture/handlers/generics.Many[...]")),
			unresolved:     named("many.dynamic", get("/api/dynamic", "fixture/handlers/generics.Many[...]")),
			resolvedName:   "GET /api/many/products:",
			unresolvedName: "GET /api/dynamic:",
			check: func(t *testing.T, doc document) {
				equal(t, "resolved Many response", answerOf(doc, "/api/many/products"), products)
				equal(t, "unresolved Many response", answerOf(doc, "/api/dynamic"), open)
			},
		},
		{
			name:           "Either",
			resolved:       named("either.product", get("/api/either/product", "fixture/handlers/generics.Either[...]")),
			unresolved:     named("either.unknown", get("/api/either", "fixture/handlers/generics.Either[...]")),
			resolvedName:   "GET /api/either/product:",
			unresolvedName: "GET /api/either:",
			check: func(t *testing.T, doc document) {
				equal(t, "resolved Either response", answerOf(doc, "/api/either/product"), product)
				equal(t, "unresolved Either response", answerOf(doc, "/api/either"), eitherOneOf)
			},
		},
		{
			name:           "Store",
			resolved:       named("envelopes.product", post("/api/envelopes/product", "fixture/handlers/generics.Store[...]")),
			unresolved:     named("envelopes.unknown", post("/api/envelopes/unknown", "fixture/handlers/generics.Store[...]")),
			resolvedName:   "POST /api/envelopes/product:",
			unresolvedName: "POST /api/envelopes/unknown:",
			check: func(t *testing.T, doc document) {
				equal(t, "resolved Store body", doc.schema("EnvelopeProductStore", "properties", "value"), product)
				equal(t, "unresolved Store body", doc.schema("EnvelopeTStore", "properties", "value"), eitherAnyOf)
			},
		},
	} {
		for _, orderCase := range []struct {
			name   string
			routes []web.Route
		}{
			{name: "resolved first", routes: []web.Route{handlerCase.resolved, handlerCase.unresolved}},
			{name: "unresolved first", routes: []web.Route{handlerCase.unresolved, handlerCase.resolved}},
		} {
			t.Run(handlerCase.name+"/"+orderCase.name, func(t *testing.T) {
				doc := documentOf(t, generator.Config{}, orderCase.routes...)
				handlerCase.check(t, doc)

				if doc.warned(handlerCase.resolvedName) {
					t.Errorf("resolved route got a warning:\n%v", doc.warnings)
				}
				if !doc.warned(handlerCase.unresolvedName) {
					t.Errorf("expected warning for %s, got:\n%v", handlerCase.unresolvedName, doc.warnings)
				}
				if len(doc.warnings) != 1 {
					t.Errorf("got %d warnings, want 1:\n%v", len(doc.warnings), doc.warnings)
				}
			})
		}
	}
}

// The function that the warning asks for says the types where it calls
// the handler, for a method of a generic type as for a generic function.
func TestAPlainFunctionDocumentsTheGenericHandlerItCalls(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/orders", "fixture/handlers/generics.ListOrders"),
		get("/api/orders/crate", "fixture/handlers/generics.ShowOrder"),
		get("/api/orders/crate/all", "fixture/handlers/generics.OpenOrders"),
	)
	order := map[string]any{"$ref": "#/components/schemas/Order"}
	orders := map[string]any{"type": "array", "items": order}

	equal(t, "a generic function's response", answerOf(doc, "/api/orders"), orders)
	equal(t, "a generic type's method's response", answerOf(doc, "/api/orders/crate"), order)
	equal(t, "a generic type's pointer method's response", answerOf(doc, "/api/orders/crate/all"), orders)
	doc.wantWarnings()
}

// answerOf returns the schema of the JSON that a GET of path answers 200
// with.
func answerOf(doc document, path string) any {
	return answerFor(doc, path, "get")
}

// answerFor returns the schema of the JSON that method on path answers 200
// with.
func answerFor(doc document, path, method string) any {
	return doc.at("paths", path, method, "responses", "200", "content", "application/json", "schema")
}
