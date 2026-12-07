package generator_test

import (
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

const (
	bearer       = "go.laravel.com/auth.via[fixture/models.User]"
	throttle     = "go.laravel.com/middleware.Throttle"
	requireStaff = "fixture/middleware.RequireStaff"
)

// headed documents one handler of the fixture's headers package behind
// the middleware, and returns the headers of each of its responses.
func headed(t *testing.T, handler string, middleware ...string) func(status string) any {
	t.Helper()

	doc := documentOf(t, generator.Config{}, get("/api/jobs", "fixture/handlers/headers."+handler, middleware...))

	return func(status string) any {
		return doc.at("paths", "/api/jobs", "get", "responses", status, "headers")
	}
}

// text is a header that the application sets to the values.
func text(required bool, values ...string) map[string]any {
	schema := map[string]any{"type": "string"}
	if len(values) > 0 {
		schema["examples"] = values
	}
	if required {
		return map[string]any{"required": true, "schema": schema}
	}

	return map[string]any{"schema": schema}
}

var (
	location = map[string]any{
		"description": "Where the client is redirected.",
		"required":    true,
		"schema":      map[string]any{"type": "string", "format": "uri-reference"},
	}
	disposition = map[string]any{
		"description": "How the browser should present the file, with its filename.",
		"required":    true,
		"schema":      map[string]any{"type": "string"},
	}
	retryAfter = map[string]any{
		"description": "How many seconds to wait before trying again.",
		"required":    true,
		"schema":      map[string]any{"type": "integer", "minimum": 1},
	}
	rateLimit = map[string]any{
		"description": "The maximum number of requests allowed in the rate-limit window.",
		"required":    true,
		"schema":      map[string]any{"type": "integer", "minimum": 1},
	}
	rateRemaining = map[string]any{
		"description": "How many requests are left in the current window.",
		"required":    true,
		"schema":      map[string]any{"type": "integer", "minimum": 0},
	}
	rateReset = map[string]any{
		"description": "When the next request is allowed, as a Unix time in seconds.",
		"required":    true,
		"schema":      map[string]any{"type": "integer", "format": "int64"},
	}
)

func TestAHeaderChainedOntoTheResponseIsRequired(t *testing.T) {
	equal(t, "Chained's 200", headed(t, "Chained")("200"), map[string]any{"X-Queue": text(true, "default")})
	// A 204 has no body to be documented with, and still has its header.
	equal(t, "Empty's 204", headed(t, "Empty")("204"), map[string]any{"X-Deleted": text(true, "1")})

	// On a helper's response, with the name in a constant, and in a
	// helper that the caller gives the name.
	equal(t, "Helped's 200", headed(t, "Helped")("200"), map[string]any{"X-Queue": text(true, "bulk")})
	equal(t, "Named's 200", headed(t, "Named")("200"), map[string]any{"X-Tagged": text(true, "1")})
}

func TestAHeaderSetOnAVariableIsOptional(t *testing.T) {
	// The statement that sets it may not run, and the walk doesn't say.
	equal(t, "Later's 200", headed(t, "Later")("200"), map[string]any{
		"X-Region": text(false),
		"X-Trace":  text(false, "on", "verbose"),
	})
	equal(t, "Either's 200", headed(t, "Either")("200"), map[string]any{"X-Lane": text(false, "fast", "slow")})
}

func TestAHeaderIsRequiredWhenEveryAnswerOfTheStatusHasIt(t *testing.T) {
	equal(t, "Both's 200", headed(t, "Both")("200"), map[string]any{
		"X-Lane": text(true, "fast", "slow"),
		"X-Slow": text(false, "1"),
	})

	// The 404 of a file that isn't there still answers, beside the 404
	// that the handler builds with a header.
	purged := headed(t, "Purged")
	equal(t, "Purged's 404", purged("404"), map[string]any{"X-Reason": text(false, "purged")})
	equal(t, "Purged's 200", purged("200"), map[string]any{"Content-Disposition": disposition})
}

func TestOneHeaderSpelledTwoWaysIsOneHeader(t *testing.T) {
	equal(t, "Cased's 200", headed(t, "Cased")("200"), map[string]any{"X-Queue": text(true, "high", "low")})
}

func TestAnErrorsHeadersAreOnItsStatus(t *testing.T) {
	busy := headed(t, "Busy")
	// The application set Retry-After, so it is a string: it may be a date.
	equal(t, "Busy's 503", busy("503"), map[string]any{"Retry-After": text(true, "120")})
	equal(t, "Busy's 204", busy("204"), nil)

	equal(t, "Locked's 423", headed(t, "Locked")("423"), map[string]any{"X-Lock-Owner": text(true, "ops")})

	missing := headed(t, "Missing")
	equal(t, "Missing's 404", missing("404"), map[string]any{"X-Searched": text(true, "tickets")})
	equal(t, "Missing's 200", missing("200"), nil)
}

func TestLaravelsResponsesHaveTheHeadersTheyAreBuiltWith(t *testing.T) {
	moved := map[string]any{
		"description": location["description"],
		"required":    true,
		"schema":      map[string]any{"type": "string", "format": "uri-reference", "examples": []string{"/api/health"}},
	}
	equal(t, "Moved's 302", headed(t, "Moved")("302"), map[string]any{"Location": moved})
	equal(t, "Returned's 302", headed(t, "Returned")("302"), map[string]any{"Location": location})

	saved := headed(t, "Saved")
	equal(t, "Saved's 200", saved("200"), map[string]any{"Content-Disposition": disposition})
	// Laravel renders the missing file's 404 afresh, without the header.
	equal(t, "Saved's 404", saved("404"), nil)
	// web.File names no file.
	equal(t, "Shown's 200", headed(t, "Shown")("200"), nil)
}

func TestContentTypeAndCookiesAreNotHeaders(t *testing.T) {
	equal(t, "Cookie's 200", headed(t, "Cookie")("200"), nil)
	equal(t, "Plain's 200", headed(t, "Plain")("200"), nil)

	doc := documentOf(t, generator.Config{},
		get("/api/invoice", "fixture/handlers/files.Invoice"),
		get("/api/rows", "fixture/handlers/parens.Header"),
		get("/api/accepted", "fixture/handlers/parens.Chained"),
	)
	response := func(path, status string) any { return doc.at("paths", path, "get", "responses", status) }
	binary := map[string]string{"type": "string", "format": "binary"}
	equal(t, "the invoice", response("/api/invoice", "200"), map[string]any{
		"description": "OK",
		"headers":     map[string]any{"Content-Disposition": disposition},
		"content":     map[string]any{"application/pdf": map[string]any{"schema": binary}},
	})
	csv := map[string]any{"text/csv": map[string]any{"schema": map[string]string{"type": "string"}}}
	equal(t, "the rows", response("/api/rows", "200"), map[string]any{"description": "OK", "content": csv})
	equal(t, "the accepted rows", response("/api/accepted", "202"), map[string]any{"description": "Accepted", "content": csv})
}

func TestThrottleDocumentsItsHeaders(t *testing.T) {
	headers := headed(t, "Chained", bearer, throttle)

	// The middleware outside the throttle answers before it runs.
	equal(t, "the 401", headers("401"), nil)
	equal(t, "the 429", headers("429"), map[string]any{
		"Retry-After":           retryAfter,
		"X-RateLimit-Limit":     rateLimit,
		"X-RateLimit-Remaining": rateRemaining,
		"X-RateLimit-Reset":     rateReset,
	})
	equal(t, "the 200", headers("200"), map[string]any{
		"X-Queue":               text(true, "default"),
		"X-RateLimit-Limit":     rateLimit,
		"X-RateLimit-Remaining": rateRemaining,
	})
}

func TestAMiddlewaresHeaderIsOnWhatItPassesOnAndNotOnItsOwn(t *testing.T) {
	staff := text(true, "1")

	headers := headed(t, "Chained", requireStaff)
	equal(t, "the 200", headers("200"), map[string]any{"X-Queue": text(true, "default"), "X-Staff": staff})
	equal(t, "the middleware's own 403", headers("403"), nil)

	// A status that the middleware and the handler both answer has the
	// header on one of the two.
	headers = headed(t, "Guarded", requireStaff)
	equal(t, "the 200", headers("200"), map[string]any{"X-Staff": staff})
	equal(t, "the 409", headers("409"), map[string]any{"X-Staff": staff})
	equal(t, "the shared 403", headers("403"), map[string]any{"X-Staff": text(false, "1")})
}

func TestMiddlewareHeadersFollowTheOrderOfTheMiddleware(t *testing.T) {
	staff := text(true, "1")
	both := map[string]any{"X-RateLimit-Limit": rateLimit, "X-RateLimit-Remaining": rateRemaining}

	outside := headed(t, "Plain", requireStaff, throttle)
	equal(t, "staff outside: the 403", outside("403"), nil)
	equal(t, "staff outside: the 429", outside("429"), map[string]any{
		"Retry-After":           retryAfter,
		"X-RateLimit-Limit":     rateLimit,
		"X-RateLimit-Remaining": rateRemaining,
		"X-RateLimit-Reset":     rateReset,
		"X-Staff":               staff,
	})
	equal(t, "staff outside: the 200", outside("200"), map[string]any{
		"X-RateLimit-Limit": rateLimit, "X-RateLimit-Remaining": rateRemaining, "X-Staff": staff,
	})

	inside := headed(t, "Plain", throttle, requireStaff)
	equal(t, "staff inside: the 403", inside("403"), both)
	equal(t, "staff inside: the 429", inside("429"), map[string]any{
		"Retry-After":           retryAfter,
		"X-RateLimit-Limit":     rateLimit,
		"X-RateLimit-Remaining": rateRemaining,
		"X-RateLimit-Reset":     rateReset,
	})
	equal(t, "staff inside: the 200", inside("200"), map[string]any{
		"X-RateLimit-Limit": rateLimit, "X-RateLimit-Remaining": rateRemaining, "X-Staff": staff,
	})
}

func TestAMiddlewaresHeaderIsRequiredOnlyWhenEveryPathSetsIt(t *testing.T) {
	// On a variable, and on one of two calls of next.
	equal(t, "Stamp", headed(t, "Plain", "fixture/middleware.Stamp")("200"), map[string]any{"X-Stamped": text(false, "1")})
	equal(t, "Sometimes", headed(t, "Plain", "fixture/middleware.Sometimes")("200"), map[string]any{"X-Sometimes": text(false, "1")})

	closed := headed(t, "Plain", "fixture/middleware.Closed")
	equal(t, "Closed's own 503", closed("503"), map[string]any{"Retry-After": text(true, "60")})
	equal(t, "Closed's 200", closed("200"), nil)
}

func TestHeaderDirectivesSayWhatTheCodeCant(t *testing.T) {
	doc := documentOf(t, generator.Config{}, get("/api/jobs", "fixture/handlers/headers.Counted", "fixture/middleware.Metered"))
	headers := func(status string) any { return doc.at("paths", "/api/jobs", "get", "responses", status, "headers") }

	cost := map[string]any{"description": "What the request cost.", "schema": map[string]string{"type": "number", "format": "double"}}
	tenant := map[string]any{"description": "The tenant the request was counted under.", "schema": map[string]string{"type": "string"}}
	equal(t, "the 200", headers("200"), map[string]any{
		"X-Checked-At": map[string]any{"schema": map[string]string{"type": "string", "format": "date-time"}},
		"X-Cost":       cost,
		// A type says what the text of a header that the code sets holds.
		"X-Page": map[string]any{"required": true, "schema": map[string]string{"type": "integer", "format": "int64"}},
		// A description is prose, and joins what the code shows.
		"X-Queue": map[string]any{
			"description": "The queue the jobs are on.",
			"required":    true,
			"schema":      map[string]any{"type": "string", "examples": []string{"default"}},
		},
		"X-Tenant": tenant,
		"X-Tier":   map[string]any{"schema": map[string]string{"$ref": "#/components/schemas/Tier"}},
		"X-Total-Count": map[string]any{
			"description": "How many jobs there are.",
			"schema":      map[string]string{"type": "integer", "format": "int64"},
		},
	})
	// * on a handler is every response it answers with, and on a
	// middleware every response it passes on.
	equal(t, "the 409", headers("409"), map[string]any{"X-Cost": cost, "X-Tenant": tenant})
	// A status on a middleware is its own response.
	equal(t, "the middleware's 402", headers("402"), map[string]any{
		"X-Plan": map[string]any{"description": "The plan that ran out.", "schema": map[string]string{"type": "string"}},
	})
	equal(t, "the enum", doc.schema("Tier", "enum"), []string{"free", "paid"})
	doc.wantWarnings()
}

func TestHeadersAreWrittenTheSameEveryTime(t *testing.T) {
	routes := []web.Route{
		get("/api/jobs", "fixture/handlers/headers.Counted", "fixture/middleware.Metered", requireStaff, throttle),
		get("/api/jobs/both", "fixture/handlers/headers.Both", throttle, "fixture/middleware.Sometimes"),
		get("/api/jobs/cased", "fixture/handlers/headers.Cased"),
		get("/api/jobs/later", "fixture/handlers/headers.Later"),
	}
	cfg := withDefaults(generator.Config{Dir: generator.Fixture(t, "app")})

	var first string
	for range 4 {
		result, err := generator.Generate(cfg, routes)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := spec.Marshal(result.Document)
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = string(encoded)
		}
		if string(encoded) != first {
			t.Fatal("two runs over the same source wrote different headers")
		}
	}
}
