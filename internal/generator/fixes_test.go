package generator_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// document is a generated document as the JSON it is written as.
type document struct {
	t        *testing.T
	root     map[string]any
	warnings []string
}

// documentOf generates the fixture application's document for routes.
func documentOf(t *testing.T, cfg generator.Config, routes ...web.Route) document {
	t.Helper()

	return documentIn(t, generator.Fixture(t, "app"), cfg, routes...)
}

// documentIn generates the document of the fixture application in dir.
func documentIn(t *testing.T, dir string, cfg generator.Config, routes ...web.Route) document {
	t.Helper()

	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = dir
	result, err := generator.Generate(withDefaults(cfg), routes)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := spec.Marshal(result.Document)
	if err != nil {
		t.Fatal(err)
	}
	doc := document{t: t}
	if err := json.Unmarshal(encoded, &doc.root); err != nil {
		t.Fatal(err)
	}
	for _, warning := range result.Warnings {
		doc.warnings = append(doc.warnings, warning.String())
	}

	return doc
}

// at returns the value at a path of keys, or nil when a key is missing.
func (d document) at(path ...string) any {
	var value any = d.root
	for _, key := range path {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[key]
	}

	return value
}

// schema returns a component schema's value at a path of keys.
func (d document) schema(name string, path ...string) any {
	return d.at(append([]string{"components", "schemas", name}, path...)...)
}

// statuses returns the statuses an operation answers with.
func (d document) statuses(path, method string) []string {
	d.t.Helper()

	responses, ok := d.at("paths", path, method, "responses").(map[string]any)
	if !ok {
		d.t.Fatalf("the document has no %s %s", method, path)
	}
	var statuses []string
	for status := range responses {
		statuses = append(statuses, status)
	}
	slices.Sort(statuses)

	return statuses
}

// parameter returns one of an operation's parameters.
func (d document) parameter(path, method, name string) map[string]any {
	parameters, _ := d.at("paths", path, method, "parameters").([]any)
	for _, parameter := range parameters {
		if p := parameter.(map[string]any); p["name"] == name {
			return p
		}
	}

	return nil
}

// warned reports whether a warning says text.
func (d document) warned(text string) bool {
	return slices.ContainsFunc(d.warnings, func(warning string) bool { return strings.Contains(warning, text) })
}

// wantWarnings fails the test unless the warnings are those that say each
// of texts, in order.
func (d document) wantWarnings(texts ...string) {
	d.t.Helper()

	ok := len(d.warnings) == len(texts)
	for i := 0; ok && i < len(texts); i++ {
		ok = strings.Contains(d.warnings[i], texts[i])
	}
	if !ok {
		d.t.Errorf("the warnings are\n  %s\nwant ones that say\n  %s", strings.Join(d.warnings, "\n  "), strings.Join(texts, "\n  "))
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()

	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Errorf("%s is %s, want %s", what, g, w)
	}
}

func get(uri, handler string, middleware ...string) web.Route {
	return web.Route{URI: uri, Methods: []string{"GET", "HEAD"}, Handler: handler, Middleware: middleware, JSON: true}
}

func post(uri, handler string, middleware ...string) web.Route {
	return web.Route{URI: uri, Methods: []string{"POST"}, Handler: handler, Middleware: middleware, JSON: true}
}

func TestPatternsAreWrittenForECMA262(t *testing.T) {
	doc := documentOf(t, generator.Config{}, post("/api/teams", "fixture/handlers/patterns.Store"))

	equal(t, "slug's pattern", doc.schema("StoreTeam", "properties", "slug", "pattern"), "^[0-9A-Za-zſK]+(?:-[0-9A-Za-zſK]+)*$")
	equal(t, "key's pattern", doc.schema("StoreTeam", "properties", "key", "pattern"), "^[A-Za-zſK][0-9A-Za-zſK]{1,9}$")
	equal(t, "color's pattern", doc.schema("StoreTeam", "properties", "color", "pattern"), `^#(?:[0-9A-Fa-f]{6})$`)

	// A pattern with no translation is left out and listed, and the field's
	// other rules are still written.
	motto := doc.schema("StoreTeam", "properties", "motto").(map[string]any)
	equal(t, "motto's x-rules", motto["x-rules"], []string{`regex:(?m)^\pL+$`})
	// Beside a pattern of its own, the length is a plain maxLength rather
	// than a second pattern, which client generators such as orval can't
	// combine.
	equal(t, "motto's pattern", motto["pattern"], `^[^\t\n\f\r ]`)
	equal(t, "motto's maxLength", motto["maxLength"], 40)
	equal(t, "motto's patterns", motto["allOf"], nil)
	equal(t, "motto's description", motto["description"], "Checked line by line, which no pattern in the document says.")
	doc.wantWarnings(`handlers/patterns/patterns.go:26: POST /api/teams: the pattern (?m)^\pL+$ can't be written as an ECMA-262 pattern ((?m) anchors a line, which the two dialects can't both say): it is listed in x-rules instead`)
}

// Every pattern in a document must compile in Node with the u flag, the
// generator's own among them.
func TestEveryPatternCompilesInNode(t *testing.T) {
	path, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node isn't installed, and the patterns must be checked in CI")
		}
		t.Skip("Node isn't installed")
	}

	everything := append(slices.Clone(routes), fixes...)
	var patterns []string
	for _, cfg := range []generator.Config{{}, {ExactLengths: true}} {
		var find func(value any)
		find = func(value any) {
			switch value := value.(type) {
			case map[string]any:
				if pattern, ok := value["pattern"].(string); ok {
					patterns = append(patterns, pattern)
				}
				for _, inner := range value {
					find(inner)
				}
			case []any:
				for _, inner := range value {
					find(inner)
				}
			}
		}
		find(documentOf(t, cfg, everything...).root)
	}
	slices.Sort(patterns)
	patterns = slices.Compact(patterns)
	if len(patterns) < 10 {
		t.Fatalf("the documents have only %d patterns", len(patterns))
	}

	const script = `
let failed = false
for (const pattern of JSON.parse(require("fs").readFileSync(0, "utf8"))) {
  try { new RegExp(pattern, "u") } catch (e) { console.log(pattern + ": " + e.message); failed = true }
}
process.exit(failed ? 1 : 0)`
	input, _ := json.Marshal(patterns)
	cmd := exec.Command(path, "-e", script)
	cmd.Stdin = strings.NewReader(string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("Node can't compile %s", out)
	}
	t.Logf("%d patterns compile", len(patterns))
}

// A helper is read with what its caller passed it: a constant argument
// chooses the branch, and a return ends the helper.
func TestAHelperAnswersAsItsArgumentsSay(t *testing.T) {
	cases := []struct {
		handler string
		want    []string
	}{
		{"Store", []string{"201"}},
		{"Show", []string{"200"}},
		{"Create", []string{"201"}},
		{"Upsert", []string{"200", "201"}},
		{"StoreEither", []string{"201"}},
		{"ShowEither", []string{"200"}},
		{"Forward", []string{"201"}},
		{"Flipped", []string{"200", "201"}},
		{"Queued", []string{"202"}},
		{"Ready", []string{"200"}},
		{"Unknown", []string{"302"}},
		{"None", []string{"204"}},
		{"Mode", []string{"200", "202", "204", "302", "410"}},
		{"Local", []string{"200"}},
	}

	var routes []web.Route
	for _, tc := range cases {
		routes = append(routes, post("/api/flow/"+tc.handler, "fixture/handlers/flow."+tc.handler))
	}
	doc := documentOf(t, generator.Config{}, routes...)
	for _, tc := range cases {
		equal(t, tc.handler+"'s statuses", doc.statuses("/api/flow/"+tc.handler, "post"), tc.want)
	}
	doc.wantWarnings()
}

// The error of a missing row answers 404 where it reaches web.Fail, and
// not where the handler deals with the miss.
func TestAMissingRowIsA404WhereItFailsTheRequest(t *testing.T) {
	cases := []struct {
		handler string
		want    []string
	}{
		{"Fails", []string{"200", "404"}},
		{"Handled", []string{"200"}},
		{"HandledInside", []string{"200"}},
		{"Switched", []string{"200", "204"}},
		{"OnlyMissing", []string{"200", "404"}},
		{"Discarded", []string{"200"}},
		{"Replaced", []string{"200"}},
		{"Transacted", []string{"204", "404", "409"}},
		{"Nested", []string{"200", "404"}},
		// Only %w wraps: an error written with %v is text in the new one.
		{"Rendered", []string{"200"}},
		{"Indexed", []string{"200", "404"}},
		{"Padded", []string{"200", "404"}},
		{"Mixed", []string{"200"}},
		{"Formatted", []string{"200"}},
		{"Uninvoked", []string{"204"}},
		{"Found", []string{"200"}},
		{"Hidden", []string{"204", "403", "404", "410"}},
		{"Owned", []string{"204", "403", "404"}},
		// AuthorizeFor asks the policy about someone it is given.
		{"Assigned", []string{"204", "403", "404"}},
		{"Literal", []string{"204", "402"}},
	}

	var routes []web.Route
	for _, tc := range cases {
		routes = append(routes, get("/api/lookups/"+tc.handler, "fixture/handlers/lookups."+tc.handler))
	}
	doc := documentOf(t, generator.Config{}, routes...)
	for _, tc := range cases {
		equal(t, tc.handler+"'s statuses", doc.statuses("/api/lookups/"+tc.handler, "get"), tc.want)
	}
	equal(t, "the 404's body", doc.at("paths", "/api/lookups/Fails", "get", "responses", "404", "content", "application/json", "schema", "$ref"), "#/components/schemas/Error")
	doc.wantWarnings("handlers/lookups/lookups.go:183: GET /api/lookups/Formatted: the format isn't a constant, so the errors it wraps can't be read: the responses they answer with aren't documented")
}

func TestMiddlewareAnswersForEveryRouteBehindIt(t *testing.T) {
	const show = "fixture/handlers/flow.Show"
	routes := []web.Route{
		get("/api/open", show),
		get("/api/staff", show, "fixture/middleware.RequireStaff"),
		get("/api/tenant", show, "fixture/middleware.(*Tenant)", "fixture/middleware.Maintenance"),
		get("/api/limited", show, "fixture/middleware.Limit.func1"),
		get("/api/elsewhere", show, "example.com/other/middleware.Guard"),
		get("/api/verified", show, "go.laravel.com/auth.via[fixture/models.User]", "go.laravel.com/auth.RequireVerifiedEmail"),
		get("/api/throttled", show, "go.laravel.com/middleware.Throttle", "go.laravel.com.unparsedBody"),
		get("/api/session", show, "go.laravel.com/auth.Authenticate"),
	}
	// One handler answers every route, so each has a name for its ID.
	for i := range routes {
		routes[i].Name = strings.TrimPrefix(routes[i].URI, "/api/")
	}
	doc := documentOf(t, generator.Config{}, routes...)

	equal(t, "an open route's statuses", doc.statuses("/api/open", "get"), []string{"200"})
	equal(t, "a staff route's statuses", doc.statuses("/api/staff", "get"), []string{"200", "403"})
	// What a middleware reads and passes on stays out of the operation.
	equal(t, "a staff route's parameters", doc.at("paths", "/api/staff", "get", "parameters"), nil)
	equal(t, "a tenant route's statuses", doc.statuses("/api/tenant", "get"), []string{"200", "404", "503"})
	equal(t, "an unreadable middleware's route's statuses", doc.statuses("/api/limited", "get"), []string{"200"})

	equal(t, "a verified route's statuses", doc.statuses("/api/verified", "get"), []string{"200", "401", "403"})
	equal(t, "a verified route's 403", doc.at("paths", "/api/verified", "get", "responses", "403", "description"), "The user's email address isn't verified.")
	equal(t, "a verified route's security", doc.at("paths", "/api/verified", "get", "security"), []map[string][]string{{"bearerAuth": {}}})
	equal(t, "a throttled route's statuses", doc.statuses("/api/throttled", "get"), []string{"200", "429"})
	equal(t, "a session route's security", doc.at("paths", "/api/session", "get", "security"), []map[string][]string{{"sessionAuth": {}}})

	doc.wantWarnings(
		"GET /api/limited: the middleware fixture/middleware.Limit.func1 couldn't be read (it is a closure, which the route table can't name), so the errors it answers with aren't documented",
		"GET /api/elsewhere: the middleware example.com/other/middleware.Guard couldn't be read (its package's source couldn't be read)",
	)
}

func TestASignedLinkHasItsQueryParameters(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/verify/{id}/{hash}", "fixture/handlers/links.Verify", "go.laravel.com/auth.via[fixture/models.User]"),
		post("/api/verify", "fixture/handlers/links.Resend"),
		get("/api/unsubscribe", "fixture/handlers/links.Unsubscribe", "go.laravel.com/middleware.ValidateSignature"),
	)

	equal(t, "the verify route's statuses", doc.statuses("/api/verify/{id}/{hash}", "get"), []string{"200", "401", "403"})
	equal(t, "the verify route's 403", doc.at("paths", "/api/verify/{id}/{hash}", "get", "responses", "403", "description"),
		"The verification link is invalid, has expired, or was sent to another user.")
	equal(t, "signature", doc.parameter("/api/verify/{id}/{hash}", "get", "signature"), map[string]any{
		"name": "signature", "in": "query", "required": true,
		"description": "The link's signature. It is part of the signed link: follow the link as it was sent.",
		"schema":      map[string]any{"type": "string", "pattern": "^[0-9A-Fa-f]{64}$"},
	})
	equal(t, "expires", doc.parameter("/api/verify/{id}/{hash}", "get", "expires"), map[string]any{
		"name": "expires", "in": "query",
		"description": "When the link stops working, as a Unix time in seconds. It is part of the signed link: follow the link as it was sent.",
		"schema":      map[string]any{"type": "integer", "format": "int64"},
	})

	equal(t, "the resend route's parameters", doc.at("paths", "/api/verify", "post", "parameters"), nil)

	// A query struct's own expires is the one documented, once.
	parameters := doc.at("paths", "/api/unsubscribe", "get", "parameters").([]any)
	var names []string
	for _, p := range parameters {
		names = append(names, p.(map[string]any)["name"].(string))
	}
	equal(t, "the unsubscribe route's parameters", names, []string{"expires", "signature"})
	equal(t, "the unsubscribe route's expires", doc.parameter("/api/unsubscribe", "get", "expires")["description"], "When the caller stops waiting.\n\nIgnored when it isn't valid.")
	equal(t, "the unsubscribe route's statuses", doc.statuses("/api/unsubscribe", "get"), []string{"204", "403"})
	doc.wantWarnings()
}

func TestFilesAndStreamsAreDocumented(t *testing.T) {
	cases := []struct {
		handler, status, media string
		schema                 any
		statuses               []string
	}{
		{"Stored", "200", "application/octet-stream", map[string]string{"type": "string", "format": "binary"}, []string{"200", "404"}},
		{"Inline", "203", "application/pdf", map[string]string{"type": "string", "format": "binary"}, []string{"203", "404"}},
		{"Export", "200", "text/csv", map[string]string{"type": "string", "format": "binary"}, []string{"200"}},
		{"Invoice", "200", "application/pdf", map[string]string{"type": "string", "format": "binary"}, []string{"200", "404"}},
		{"All", "200", "application/json", map[string]any{"type": "array", "items": map[string]string{"$ref": "#/components/schemas/File"}}, []string{"200"}},
		{"Log", "200", "text/plain", map[string]string{"type": "string"}, []string{"200"}},
		{"Events", "200", "text/event-stream", map[string]string{"type": "string"}, []string{"200"}},
		{"Either", "200", "application/octet-stream", map[string]string{"type": "string", "format": "binary"}, []string{"200", "404"}},
	}

	var routes []web.Route
	for _, tc := range cases {
		routes = append(routes, get("/api/files/"+tc.handler, "fixture/handlers/files."+tc.handler))
	}
	doc := documentOf(t, generator.Config{}, routes...)
	for _, tc := range cases {
		equal(t, tc.handler+"'s statuses", doc.statuses("/api/files/"+tc.handler, "get"), tc.statuses)
		equal(t, tc.handler+"'s schema", doc.at("paths", "/api/files/"+tc.handler, "get", "responses", tc.status, "content", tc.media, "schema"), tc.schema)
	}
	// A handler that answers JSON or a file documents both.
	equal(t, "Either's JSON", doc.at("paths", "/api/files/Either", "get", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/File")
	doc.wantWarnings()
}

// rule.In's values are read from a list that is the same for every
// request, and not from one that something changes.
func TestInReadsListsThatNeverChange(t *testing.T) {
	doc := documentOf(t, generator.Config{}, post("/api/choices", "fixture/handlers/enums.Store"))
	property := func(name string, path ...string) any {
		return doc.schema("Choices", append([]string{"properties", name}, path...)...)
	}

	// A slice expression, which may be any part of the list, isn't read.
	equal(t, "size", property("size", "enum"), nil)
	equal(t, "color", property("color", "enum"), nil)
	equal(t, "shade", property("shade", "enum"), []string{"light", "dark"})
	equal(t, "both", property("both", "enum"), nil)
	// Every value of the enum is the enum itself.
	equal(t, "status", property("status"), map[string]string{"$ref": "#/components/schemas/Status"})
	equal(t, "statuses", property("statuses", "items"), map[string]string{"$ref": "#/components/schemas/Status"})
	equal(t, "open", property("open"), map[string]any{"type": "string", "enum": []string{"open"}})
	equal(t, "local", property("local", "enum"), []string{"a", "b"})
	equal(t, "mixed", property("mixed", "enum"), []string{"x", "a", "b"})
	equal(t, "not", property("not", "not"), map[string]any{"enum": []string{"a", "b"}})

	for _, name := range []string{"tier", "plan", "channel", "region", "sort", "shadow"} {
		equal(t, name, property(name), map[string]string{"type": "string"})
	}

	const why = " are built when the request arrives, so they aren't documented: pass constants or a package-level list of them, or declare them with //openapi:type"
	doc.wantWarnings(
		"POST /api/choices: the values of Size"+why,
		"POST /api/choices: the values of Color"+why,
		"POST /api/choices: the values of Both"+why,
		"POST /api/choices: the values of Tier"+why,
		"POST /api/choices: the values of Plan"+why,
		"POST /api/choices: the values of Channel"+why,
		"POST /api/choices: the values of Region"+why,
		"POST /api/choices: the values of Sort"+why,
		"POST /api/choices: the values of Shadow"+why,
	)
}

// Laravel ignores an optional query parameter that isn't valid, so the
// document marks it and keeps the schema of the values that mean something.
func TestOptionalQueryParametersAreMarkedLenient(t *testing.T) {
	doc := documentOf(t, generator.Config{}, get("/api/tickets", "fixture/handlers/tickets.Index"))

	status := doc.parameter("/api/tickets", "get", "status")
	equal(t, "status", status, map[string]any{
		"name": "status", "in": "query",
		"description": "Keeps the tickets in this status.\n\nIgnored when it isn't valid.",
		"schema":      map[string]string{"$ref": "#/components/schemas/Status"},
		"x-lenient":   true,
	})
	limit := doc.parameter("/api/tickets", "get", "limit")
	equal(t, "limit's schema", limit["schema"], map[string]any{"type": "integer", "format": "int64", "minimum": 1, "maximum": 100})
	equal(t, "limit's marker", limit["x-lenient"], true)
	equal(t, "priorities' marker", doc.parameter("/api/tickets", "get", "priorities[]")["x-lenient"], true)

	// Any text is valid for a string without rules, so nothing is ignored.
	search := doc.parameter("/api/tickets", "get", "search")
	equal(t, "search", search, map[string]any{
		"name": "search", "in": "query", "description": "Keeps the tickets whose subject holds this text.",
		"schema": map[string]string{"type": "string"},
	})

	// A pointer makes a parameter optional. A query string can't send
	// null, so the schema doesn't allow it.
	equal(t, "min_priority's schema", doc.parameter("/api/tickets", "get", "min_priority")["schema"], map[string]any{"type": "integer", "format": "int64"})
	equal(t, "except's schema", doc.parameter("/api/tickets", "get", "except")["schema"], map[string]any{"$ref": "#/components/schemas/Status"})

	// A required parameter fails the request, and is never ignored.
	team := doc.parameter("/api/tickets", "get", "team")
	equal(t, "team's marker", team["x-lenient"], nil)
	equal(t, "team's description", team["description"], "The team whose tickets to list.\n\nMust be at most 40 characters, not counting surrounding whitespace.")
	equal(t, "the statuses", doc.statuses("/api/tickets", "get"), []string{"200", "400"})
}

// fixes are the routes of the fixture application that the tests in this
// file document, beside the routes of the golden document.
var fixes = []web.Route{
	post("/api/teams", "fixture/handlers/patterns.Store"),
	get("/api/verify/{id}/{hash}", "fixture/handlers/links.Verify"),
	post("/api/devices", "fixture/handlers/formats.Store"),
}

// The values a struct holds before the query string is read into it are
// the parameters' defaults.
func TestQueryDefaultsAreReadFromTheStructReadInto(t *testing.T) {
	doc := documentOf(t, generator.Config{}, get("/api/listing", "fixture/handlers/enums.List"))

	equal(t, "sort", doc.parameter("/api/listing", "get", "sort")["schema"], map[string]string{"type": "string", "default": "newest"})
	equal(t, "size", doc.parameter("/api/listing", "get", "size")["schema"], map[string]any{"type": "integer", "format": "int64", "default": 20})
	doc.wantWarnings()
}

// A string that rule.In checks against every constant of a named type is
// documented as that type's component, as a field of the type is: a client
// then has one type for the value, and not a second with the same values.
func TestInOverATypesConstantsRefersToItsEnum(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		post("/api/choices", "fixture/handlers/enums.Store"),
		get("/api/choices", "fixture/handlers/enums.List"),
	)
	const status = "#/components/schemas/Status"
	property := func(name string) any { return doc.schema("Choices", "properties", name) }

	equal(t, "Status", doc.schema("Status", "enum"), []string{"open", "closed"})
	equal(t, "stage", property("stage"), map[string]string{"$ref": status, "description": "Where the ticket stands."})
	equal(t, "stages", property("stages"), map[string]any{"type": "array", "items": map[string]string{"$ref": status}})
	equal(t, "listed", property("listed"), map[string]string{"$ref": status})

	// Values that only happen to be a type's, and a part of a type's
	// values, stay the field's own.
	equal(t, "phase", property("phase"), map[string]any{"type": "string", "enum": []string{"open", "closed"}})
	equal(t, "step", property("step"), map[string]any{"type": "string", "enum": []string{"open"}})

	// A query parameter keeps its description and default beside the
	// reference.
	stage := doc.parameter("/api/choices", "get", "stage")
	equal(t, "the stage parameter's schema", stage["schema"], map[string]string{"$ref": status, "default": "open"})
	equal(t, "the stage parameter's description", stage["description"], "The stage of the tickets to list.\n\nIgnored when it isn't valid.")
}
