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
	get("/api/either", "fixture/handlers/generics.Either[...]"),
	get("/api/unused", "fixture/handlers/generics.Unused[...]"),
	get("/api/hidden", "fixture/handlers/generics.Hidden[...]"),
	get("/api/boxes", "fixture/handlers/generics.Box[...].Show-fm"),
	get("/api/boxes/all", "fixture/handlers/generics.(*Box[...]).Open-fm"),
	named("crates.product", get("/api/crates/product", "fixture/handlers/generics.Crate[...].Show-fm")),
	named("crates.order", get("/api/crates/order", "fixture/handlers/generics.Crate[...].Show-fm")),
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

	// A closure in a generic function is a closure still, and is reported
	// at the function that declares it.
	doc = documentOf(t, generator.Config{}, get("/api/inline", "fixture/handlers/generics.List[...].func1"))
	equal(t, "a closure's operation ID", doc.at("paths", "/api/inline", "get", "operationId"), nil)
	doc.wantWarnings("handlers/generics/generics.go:23: GET /api/inline: the handler is a closure, which the route table can't name")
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

// Used with two lists of types, or with none that the source shows, the
// handler's routes can't be told apart: matching a route to the call that
// registered it would be a guess. Each type parameter is documented by its
// constraint, which is all that is sure, and one warning at the handler
// says what was found and what to write instead.
func TestAGenericHandlerUsedWithSeveralTypesIsDocumentedByItsConstraint(t *testing.T) {
	doc := documentOf(t, generator.Config{}, generic...)
	const file = "handlers/generics/generics.go"
	open := map[string]any{"type": "array", "items": map[string]any{}}
	instead := ", so T is documented by its constraint. Call it from a plain function for each route to document its types"

	equal(t, "a function's first response", answerOf(doc, "/api/many/products"), open)
	equal(t, "a function's second response", answerOf(doc, "/api/many/orders"), open)
	equal(t, "an unused function's response", answerOf(doc, "/api/unused"), open)
	equal(t, "a method's first response", answerOf(doc, "/api/crates/product"), map[string]any{})
	equal(t, "a method's second response", answerOf(doc, "/api/crates/order"), map[string]any{})
	// The constraint Product | Order says that the value is one of two.
	equal(t, "a constrained function's response", answerOf(doc, "/api/either"), map[string]any{"oneOf": []any{
		map[string]any{"$ref": "#/components/schemas/Product"},
		map[string]any{"$ref": "#/components/schemas/Order"},
	}})

	many := ": the handler generics.Many has type parameters, and the application uses it as Many[Product] and Many[Order]: the route table doesn't say which this route has" + instead
	crate := ": the handler generics.Crate.Show has type parameters, and the application uses it as Crate[Product].Show and Crate[Order].Show: the route table doesn't say which this route has" + instead
	doc.wantWarnings(
		file+":29: GET /api/many/products"+many,
		file+":29: GET /api/many/orders"+many,
		file+":35: GET /api/either: the handler generics.Either has type parameters, and the application uses it as Either[Product] and Either[Order]: the route table doesn't say which this route has"+instead,
		file+":41: GET /api/unused: the handler generics.Unused has type parameters, and the application's source never uses it with its type arguments"+instead,
		file+":69: GET /api/crates/product"+crate,
		file+":69: GET /api/crates/order"+crate,
	)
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
	return doc.at("paths", path, "get", "responses", "200", "content", "application/json", "schema")
}
