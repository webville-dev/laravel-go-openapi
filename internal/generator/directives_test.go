package generator_test

import (
	"strings"
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

// annotated are the routes of the fixture's package that uses directives.
var annotated = []web.Route{
	get("/api/events", "fixture/handlers/annotated.Index", "fixture/middleware.Quota"),
	get("/api/events/search", "fixture/handlers/annotated.Search"),
	get("/api/events/internal", "fixture/handlers/annotated.Internal"),
	get("/api/events/{event}", "fixture/handlers/annotated.Show"),
	get("/api/debug", "fixture/handlers/hidden.Debug"),
}

// A directive says what the code can't, and the document has no warnings
// left.
func TestDirectivesSayWhatTheCodeCant(t *testing.T) {
	cfg := generator.Config{Dir: generator.Fixture(t, "app")}
	result, err := generator.Generate(withDefaults(cfg), annotated)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := spec.Marshal(result.Document)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "directives.golden.json", string(encoded))
	if len(result.Warnings) > 0 {
		t.Errorf("the warnings are %v, want none", result.Warnings)
	}
}

func TestProseDirectivesReplaceTheDocComment(t *testing.T) {
	doc := documentOf(t, generator.Config{}, annotated...)
	index := func(path ...string) any { return doc.at(append([]string{"paths", "/api/events", "get"}, path...)...) }

	equal(t, "the summary", index("summary"), "List the events")
	// Each //openapi:description is a line, and an empty one a paragraph break.
	equal(t, "the description", index("description"), "Newest first.\n\nStaff see every tenant's.")
	// A handler's tags replace its package's, which //openapi:tag renames.
	equal(t, "the tags", index("tags"), []string{"Events", "Audit"})
	equal(t, "the package's tag", doc.at("paths", "/api/events/search", "get", "tags"), []string{"Reports"})
	equal(t, "the tags' descriptions", doc.at("tags"), []map[string]string{
		{"name": "Audit"},
		{"name": "Events"},
		{"name": "Reports", "description": "Says with directives what its code can't."},
	})

	show := func(path ...string) any {
		return doc.at(append([]string{"paths", "/api/events/{event}", "get"}, path...)...)
	}
	equal(t, "deprecated", show("deprecated"), true)
	equal(t, "the reason", show("description"), "Deprecated: Use the list.")
}

func TestHideLeavesAnOperationOut(t *testing.T) {
	doc := documentOf(t, generator.Config{}, annotated...)

	// By the handler, and by the package.
	equal(t, "the hidden handler", doc.at("paths", "/api/events/internal"), nil)
	equal(t, "the hidden package", doc.at("paths", "/api/debug"), nil)
	equal(t, "the hidden package's component", doc.schema("Debug"), nil)
}

func TestResponseDirectivesAddWhatTheWalkCantSee(t *testing.T) {
	doc := documentOf(t, generator.Config{}, annotated...)
	response := func(status string, path ...string) any {
		return doc.at(append([]string{"paths", "/api/events", "get", "responses", status}, path...)...)
	}

	equal(t, "the statuses", doc.statuses("/api/events", "get"), []string{"200", "402", "409", "429", "503"})
	// A Go type fills in the body that the handler passes as any.
	equal(t, "200", response("200"), map[string]any{
		"description": "The events.",
		"content": map[string]any{"application/json": map[string]any{
			"schema": map[string]any{"type": "array", "items": map[string]string{"$ref": "#/components/schemas/Event"}},
		}},
	})
	// An error status has Laravel's error body unless it says otherwise.
	equal(t, "402", response("402", "content", "application/json", "schema", "$ref"), "#/components/schemas/Error")
	equal(t, "402", response("402", "description"), "The plan doesn't include the audit trail.")
	equal(t, "409", response("409"), map[string]string{"description": "Conflict"})
	equal(t, "503", response("503", "content"), map[string]any{"text/plain": map[string]any{"schema": map[string]string{"type": "string"}}})
	// A middleware's directive is on every route behind it.
	equal(t, "429", response("429", "description"), "The tenant is over its quota.")

	// @error with a description, on a status the walk didn't find.
	equal(t, "404", doc.at("paths", "/api/events/{event}", "get", "responses", "404", "description"), "No such event.")
}

func TestTypeDirectivesDescribeOpenValues(t *testing.T) {
	doc := documentOf(t, generator.Config{}, annotated...)
	property := func(name string, path ...string) any {
		return doc.schema("EventBase", append([]string{"properties", name}, path...)...)
	}
	ref := func(name string) map[string]string { return map[string]string{"$ref": "#/components/schemas/" + name} }
	null := map[string]string{"type": "null"}

	// A sibling property chooses the type: the struct is oneOf a case for
	// each value and nothing else, and the discriminator maps each value
	// to its case.
	discriminator := map[string]any{
		"propertyName": "kind",
		"mapping": map[string]string{
			"order":  "#/components/schemas/EventPayloadOrder",
			"refund": "#/components/schemas/EventPayloadRefund",
		},
	}
	equal(t, "the struct", doc.schema("Event"), map[string]any{
		"description":   "One entry of the audit trail.",
		"oneOf":         []any{ref("EventPayloadOrder"), ref("EventPayloadRefund")},
		"discriminator": discriminator,
	})
	// A case is whole: the properties every case has, and its own two,
	// with the descriptions the struct gives them.
	equal(t, "a case", doc.schema("EventPayloadOrder"), map[string]any{
		"description": `An Event when its kind is "order".`,
		"allOf": []any{ref("EventBase"), map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind":    map[string]string{"description": "Says which type Payload holds.", "type": "string", "const": "order"},
				"payload": map[string]any{"description": "What happened, or null once it has been purged.", "anyOf": []any{ref("OrderPayload"), null}},
			},
			"required": []string{"kind", "payload"},
		}},
	})
	equal(t, "the shared properties' description", doc.schema("EventBase", "description"), "What every Event has, whichever its kind is.")
	equal(t, "the shared properties' type", doc.schema("EventBase", "type"), "object")
	equal(t, "the shared required properties", doc.schema("EventBase", "required"), []string{"id", "changes", "attachment", "actor", "level", "priority", "meta", "Source", "legacy"})
	equal(t, "the property that chooses, among the shared ones", property("kind"), nil)
	equal(t, "the chosen property, among the shared ones", property("payload"), nil)

	// Types that nothing chooses between are oneOf.
	equal(t, "a union", property("attachment"), map[string]any{"oneOf": []any{ref("Note"), ref("Link"), null}})
	// A type of a package the file doesn't import is named by its path.
	equal(t, "a type by its path", property("actor"), ref("User"))
	// Values are an enum.
	equal(t, "values", property("level", "enum"), []string{"low", "high"})
	// On a type that writes its own JSON, and on an interface.
	equal(t, "a type", property("meta"), map[string]any{
		"description":          "Writes its own JSON.",
		"type":                 "object",
		"additionalProperties": map[string]string{"type": "string"},
	})
	equal(t, "an interface", property("Source"), map[string]any{"description": "Where an event came from.", "examples": []string{"webhook"}})

	// The values of a rule that is built when the request arrives.
	equal(t, "sort", doc.parameter("/api/events/search", "get", "sort")["schema"], map[string]any{"type": "string", "enum": []string{"at", "-at"}})
	equal(t, "a list's values", doc.parameter("/api/events/search", "get", "kinds[]")["schema"], map[string]any{
		"type": "array", "items": map[string]any{"type": "string", "enum": []string{"order", "refund"}},
	})
}

// The component of the properties that every case has is named after the
// struct, and never takes a name that a type of the application has, nor
// gives its own up to one.
func TestTheSharedPropertiesOfAUnionHaveANameOfTheirOwn(t *testing.T) {
	ref := func(name string) map[string]string { return map[string]string{"$ref": "#/components/schemas/" + name} }
	parcels, bases := get("/api/parcels", "fixture/handlers/unions.Parcels"), get("/api/bases", "fixture/handlers/unions.Bases")
	weight := map[string]any{"weight": map[string]string{"type": "integer", "format": "int64"}}

	// The application's ParcelBase is documented first.
	doc := documentOf(t, generator.Config{}, bases, parcels)
	equal(t, "the type", doc.schema("ParcelBase", "properties"), weight)
	equal(t, "the shared properties", doc.schema("ParcelBase2", "required"), []string{"id"})
	equal(t, "a case's shared properties", doc.schema("ParcelContentsBox", "allOf").([]any)[0], ref("ParcelBase2"))

	// And the struct that one property chooses in is.
	doc = documentOf(t, generator.Config{}, parcels, bases)
	equal(t, "the shared properties", doc.schema("ParcelBase", "required"), []string{"id"})
	equal(t, "a case's shared properties", doc.schema("ParcelContentsBox", "allOf").([]any)[0], ref("ParcelBase"))
	equal(t, "the type", doc.schema("UnionsParcelBase", "properties"), weight)
	equal(t, "the type's response", doc.at("paths", "/api/bases", "get", "responses", "200", "content", "application/json", "schema", "items"), ref("UnionsParcelBase"))
}

// A struct of only the property that chooses and the one it chooses for
// has nothing to share, so its cases are plain objects.
func TestAUnionWithNoSharedPropertiesHasNoBase(t *testing.T) {
	doc := documentOf(t, generator.Config{}, get("/api/pairs", "fixture/handlers/unions.Pairs"))

	equal(t, "the shared properties", doc.schema("PairBase"), nil)
	equal(t, "a case", doc.schema("PairValueBag"), map[string]any{
		"description": `A Pair when its kind is "bag".`,
		"type":        "object",
		"properties": map[string]any{
			"kind":  map[string]string{"type": "string", "const": "bag"},
			"value": map[string]string{"$ref": "#/components/schemas/Bag"},
		},
		"required": []string{"kind", "value"},
	})
	equal(t, "the struct", doc.schema("Pair", "properties"), nil)
}

func TestFreeformExampleDescriptionAndDeprecated(t *testing.T) {
	doc := documentOf(t, generator.Config{}, annotated...)
	property := func(name string) any { return doc.schema("EventBase", "properties", name) }

	equal(t, "freeform", property("changes"), map[string]any{
		"description":          "The fields that changed, by name.",
		"type":                 "object",
		"additionalProperties": map[string]any{},
		"examples":             []any{map[string]string{"status": "paid"}},
	})
	// A string's example is JSON or the text itself.
	equal(t, "examples", doc.schema("EventBase", "properties", "level", "examples"), []string{"high", "low"})
	equal(t, "a type's description", doc.schema("Event", "description"), "One entry of the audit trail.")
	equal(t, "deprecated", property("priority"), map[string]any{
		"description": "Deprecated: Use level.", "type": "integer", "format": "int64", "deprecated": true,
	})
	// Go's own Deprecated: paragraph says the same.
	equal(t, "Deprecated:", doc.schema("EventBase", "properties", "legacy", "deprecated"), true)
}

// misused are the routes of the fixture application whose directives are
// wrong.
var misused = []web.Route{
	post("/api/things", "fixture/handlers/misuse.Store", "fixture/middleware.Gate"),
	get("/api/things/{thing}", "fixture/handlers/misuse.Show"),
	get("/api/detached", "fixture/handlers/misuse.Detached"),
	get("/api/secret", "fixture/handlers/misuse.Secret"),
	get("/api/headed", "fixture/handlers/misuse.Headed", "fixture/middleware.Stamp"),
}

// Every directive that is misspelled, misplaced, malformed, redundant, or
// at odds with the code is reported.
func TestMisusedDirectivesAreReported(t *testing.T) {
	doc := documentIn(t, generator.Fixture(t, "misuse"), generator.Config{}, misused...)

	golden(t, "misuse.golden.txt", strings.Join(doc.warnings, "\n")+"\n")
}

// A directive is checked where it is written, whether or not a route
// reaches it: on a handler that no route has or that is hidden, on a
// middleware that no route runs, and on a type that no body holds. Its
// problem is worded as it is on a route, and reported once.
func TestDirectivesOnCodeNoRouteReachesAreChecked(t *testing.T) {
	doc := documentIn(t, generator.Fixture(t, "misuse"), generator.Config{}, misused...)

	var got []string
	for _, warning := range doc.warnings {
		if strings.HasPrefix(warning, "handlers/misuse/unreached.go:") || strings.HasPrefix(warning, "middleware/unused.go:") || strings.HasPrefix(warning, "middleware/methods.go:") {
			got = append(got, warning)
		}
	}
	// The directives with nothing wrong are as silent as they are on a
	// route.
	equal(t, "the problems", got, []string{
		`handlers/misuse/unreached.go:7: //openapi:response names Nope, which isn't a type this file can see`,
		`handlers/misuse/unreached.go:8: //openapi:response names models.User, but this file doesn't import models: import it, or name the type with its package's path, as "import/path".Type`,
		`handlers/misuse/unreached.go:9: //openapi:response names "fixture/nowhere".User, but the application has no package "fixture/nowhere"`,
		`handlers/misuse/unreached.go:10: //openapi:response 204 has a body, and a 204 response never has one: remove Other`,
		`handlers/misuse/unreached.go:11: //openapi:response 302 @error: @error is Laravel's error body, which only a status of 400 or more has`,
		`handlers/misuse/unreached.go:22: //openapi:response names Nope, which isn't a type this file can see`,
		`handlers/misuse/unreached.go:23: //openapi:response names models.User, but this file doesn't import models: import it, or name the type with its package's path, as "import/path".Type`,
		`handlers/misuse/unreached.go:24: //openapi:response names "fixture/nowhere".User, but the application has no package "fixture/nowhere"`,
		`handlers/misuse/unreached.go:25: //openapi:response 204 has a body, and a 204 response never has one: remove Other`,
		`handlers/misuse/unreached.go:26: //openapi:response 302 @error: @error is Laravel's error body, which only a status of 400 or more has`,
		`handlers/misuse/unreached.go:38: //openapi:type Nope: it names Nope, which isn't a type this file can see`,
		`handlers/misuse/unreached.go:40: //openapi:type kind: a=Nope | b=Other: it names Nope, which isn't a type this file can see`,
		`handlers/misuse/unreached.go:42: //openapi:type "a" | Other: it mixes types and values: list the types a value holds, or the values a field takes`,
		`handlers/misuse/unreached.go:44: //openapi:type Other |: a member is missing between two |`,
		`handlers/misuse/unreached.go:53: Both has both //openapi:freeform and //openapi:type, which can't both be so: neither is applied`,
		`handlers/misuse/unreached.go:56: //openapi:type Nope: it names Nope, which isn't a type this file can see`,
		`handlers/misuse/unreached.go:63: //openapi:type Nope | Other: it names Nope, which isn't a type this file can see`,
		`handlers/misuse/unreached.go:70: //openapi:summary Shows a retired thing restates the doc comment's first sentence: remove it`,
		`handlers/misuse/unreached.go:71: //openapi:deprecated restates the doc comment's Deprecated: paragraph: remove one of them`,
		// A middleware's responses are read from its type, so a method's
		// have no effect, and the type that one names isn't looked for.
		`middleware/methods.go:10: Paywall.Handle is a method, so //openapi:response has no effect: declare the middleware's responses on its type, Paywall`,
		`middleware/methods.go:11: Paywall.Handle is a method, so //openapi:response has no effect: declare the middleware's responses on its type, Paywall`,
		`middleware/unused.go:7: //openapi:response names Nope, which isn't a type this file can see`,
		`middleware/unused.go:8: //openapi:response names models.User, but this file doesn't import models: import it, or name the type with its package's path, as "import/path".Type`,
		`middleware/unused.go:9: //openapi:response names "fixture/nowhere".User, but the application has no package "fixture/nowhere"`,
		`middleware/unused.go:10: //openapi:response 204 has a body, and a 204 response never has one: remove Gone`,
		`middleware/unused.go:11: //openapi:response 302 @error: @error is Laravel's error body, which only a status of 400 or more has`,
		`middleware/unused.go:22: //openapi:response names Nope, which isn't a type this file can see`,
	})

	// A type is checked and not documented: one that only such a directive
	// names is no component.
	equal(t, "the type an unreached directive names", doc.schema("Quiet"), nil)
	equal(t, "the hidden route", doc.at("paths", "/api/secret"), nil)
}

// A fact that the code proves beats a directive.
func TestTheCodeBeatsADirective(t *testing.T) {
	doc := documentIn(t, generator.Fixture(t, "misuse"), generator.Config{}, misused...)
	property := func(component, name string, path ...string) any {
		return doc.schema(component, append([]string{"properties", name}, path...)...)
	}

	equal(t, "a typed field", property("Thing", "other"), map[string]string{"$ref": "#/components/schemas/Other"})
	equal(t, "a string", property("Thing", "name"), map[string]string{"type": "string"})
	equal(t, "a number", property("Thing", "count", "enum"), nil)
	equal(t, "an example of another type", property("Thing", "size", "examples"), nil)
	equal(t, "the rules' values", property("Form", "tone", "enum"), []string{"calm", "firm"})
	equal(t, "an example the rules refuse", property("Form", "voice", "examples"), nil)
	equal(t, "the body", doc.at("paths", "/api/things", "post", "responses", "200", "content", "application/json", "schema", "$ref"), "#/components/schemas/Thing")
	equal(t, "the statuses", doc.statuses("/api/things", "post"), []string{"200", "201", "403", "422"})
	// A middleware takes //openapi:response and nothing else.
	equal(t, "the middleware's summary", doc.at("paths", "/api/things", "post", "summary"), "Save a thing")

	// Types that could pass for each other are anyOf.
	equal(t, "an ambiguous union", property("Thing", "either"), map[string]any{"anyOf": []any{
		map[string]string{"$ref": "#/components/schemas/Other"},
		map[string]string{"$ref": "#/components/schemas/Wide"},
	}})
	// A comment with a space isn't a directive, and stays where it is.
	if description, _ := doc.at("paths", "/api/things/{thing}", "get", "description").(string); !strings.Contains(description, "openapi:tag Things") {
		t.Errorf("the description is %q, want the comment kept", description)
	}
}

func TestCoverageCountsTheSummaries(t *testing.T) {
	dir := generator.Fixture(t, "misuse")
	result, err := generator.Generate(withDefaults(generator.Config{Dir: dir}), misused)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "the coverage", result.Coverage, generator.Coverage{
		Operations: 4,
		Summarized: 3,
		Undocumented: []generator.Undocumented{
			{Pos: "handlers/misuse/misuse.go:135", Handler: "misuse.Detached", Routes: []string{"GET /api/detached"}},
		},
	})
	equal(t, "the line", result.Coverage.Undocumented[0].String(), "handlers/misuse/misuse.go:135: misuse.Detached (GET /api/detached)")

	// A missing summary is a warning only when the application asks.
	missing := "the handler misuse.Detached has no summary"
	if doc := documentIn(t, dir, generator.Config{}, misused...); doc.warned(missing) {
		t.Errorf("a missing summary is a warning without RequireSummaries")
	}
	if doc := documentIn(t, dir, generator.Config{RequireSummaries: true}, misused...); !doc.warned(missing) {
		t.Errorf("the warnings are %v, want one for the missing summary", doc.warnings)
	}
}
