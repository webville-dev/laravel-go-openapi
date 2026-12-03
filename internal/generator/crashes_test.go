package generator_test

import (
	"testing"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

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
