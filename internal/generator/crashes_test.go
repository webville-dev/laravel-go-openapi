package generator_test

import (
	"testing"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// The route table names a handler with type parameters without its type
// arguments, as generics.List[...] and generics.Box[...].Show. Its
// operation is named as any other handler's is, without the brackets.
func TestAGenericHandlersOperationIsNamedWithoutItsTypeArguments(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/lists", "fixture/handlers/generics.List[...]"),
		get("/api/boxes", "fixture/handlers/generics.Box[...].Show"),
	)

	equal(t, "a generic function's operation ID", doc.at("paths", "/api/lists", "get", "operationId"), "generics.list")
	equal(t, "a generic type's method's operation ID", doc.at("paths", "/api/boxes", "get", "operationId"), "generics.box.show")
}
