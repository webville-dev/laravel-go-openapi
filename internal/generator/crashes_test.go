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

// A method that is called through parentheses is the same method: its
// status and media type are read as they are without them.
func TestAParenthesizedResponseMethodIsRead(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/parens/status", "fixture/handlers/parens.Status"),
		get("/api/parens/header", "fixture/handlers/parens.Header"),
		get("/api/parens/chained", "fixture/handlers/parens.Chained"),
	)
	media := func(path, status string) []string {
		content, _ := doc.at("paths", path, "get", "responses", status, "content").(map[string]any)
		var types []string
		for one := range content {
			types = append(types, one)
		}

		return types
	}

	equal(t, "Status's statuses", doc.statuses("/api/parens/status", "get"), []string{"201"})
	equal(t, "Header's media types", media("/api/parens/header", "200"), []string{"text/csv"})
	equal(t, "Chained's statuses", doc.statuses("/api/parens/chained", "get"), []string{"202"})
	equal(t, "Chained's media types", media("/api/parens/chained", "202"), []string{"text/csv"})
	doc.wantWarnings()
}
