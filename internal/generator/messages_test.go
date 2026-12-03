package generator_test

import (
	"testing"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// The message an error is sent with describes its response, and the
// responses with several causes list them.
func TestAnErrorsMessageDescribesItsResponse(t *testing.T) {
	const archive = "/api/projects/{project}/archive"
	doc := documentOf(t, generator.Config{},
		post(archive, "fixture/handlers/conflicts.Archive", "fixture/middleware.RequireStaff"),
		get("/api/lookups/Transacted", "fixture/handlers/lookups.Transacted"),
	)
	description := func(path, method, status string) any {
		return doc.at("paths", path, method, "responses", status, "description")
	}

	equal(t, "a fixed message", description("/api/lookups/Transacted", "get", "409"), "The ticket is closed.")
	// What the message is formatted with is left out.
	equal(t, "formatted messages", description(archive, "post", "409"),
		"- Project … is already archived.\n- …% of project …'s tasks are open.")
	equal(t, "the middleware's and the handler's 403", description(archive, "post", "403"),
		"- Only staff may do this.\n- The user isn't allowed to do this.")
}
