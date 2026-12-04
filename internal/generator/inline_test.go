package generator_test

import (
	"testing"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// Rules passed to ValidateInto, ValidateInInto, and QueryInto are the ones
// Laravel runs, in place of the Rules method of the struct they are read
// into. The structs it holds and embeds keep their own.
func TestRulesPassedByTheHandlerAreDocumented(t *testing.T) {
	doc := documentOf(t, generator.Config{ExactLengths: true},
		post("/api/squads", "fixture/handlers/inline.Store"),
		post("/api/squads/bagged", "fixture/handlers/inline.Bagged"),
		get("/api/squads", "fixture/handlers/inline.Index"),
	)
	body := func(path string, keys ...string) any {
		return doc.at(append([]string{"paths", path, "post", "requestBody", "content", "application/json", "schema"}, keys...)...)
	}

	equal(t, "ValidateInto's body", body("/api/squads"), map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name":  map[string]any{"type": "string", "minLength": 1, "maxLength": 120},
			"seats": map[string]any{"type": "integer", "format": "int64", "minimum": 1},
			"lead":  map[string]any{"$ref": "#/components/schemas/Lead"},
		},
		"required": []string{"name"},
	})
	equal(t, "the held struct's own rules", doc.schema("Lead", "required"), []string{"email"})

	equal(t, "ValidateInInto's body", body("/api/squads/bagged"), map[string]any{
		"type": "object",
		"properties": map[string]any{
			"reason": map[string]any{"type": "string", "minLength": 1},
			"code":   map[string]any{"type": "string", "minLength": 6, "maxLength": 6},
		},
		"required": []string{"reason", "code"},
	})

	owner := doc.parameter("/api/squads", "get", "owner")
	equal(t, "QueryInto's required parameter", owner["required"], true)
	equal(t, "QueryInto's required parameter's schema", owner["schema"], map[string]any{"type": "string", "format": "uuid", "minLength": 1})
	equal(t, "QueryInto's optional parameter", doc.parameter("/api/squads", "get", "limit")["schema"], map[string]any{
		"type": "integer", "format": "int64", "minimum": 1, "maximum": 100,
	})
	// A required parameter is the one that can fail the request.
	equal(t, "QueryInto's statuses", doc.statuses("/api/squads", "get"), []string{"204", "400"})
	doc.wantWarnings()
}

func TestRulesPassedByTheHandlerReplaceTheFormsOwn(t *testing.T) {
	doc := documentOf(t, generator.Config{ExactLengths: true},
		post("/api/squads", "fixture/handlers/inline.Create"),
		post("/api/squads/rename", "fixture/handlers/inline.Rename"),
		get("/api/squads/search", "fixture/handlers/inline.Search"),
	)
	body := func(path string) any {
		return doc.at("paths", path, "post", "requestBody", "content", "application/json", "schema")
	}

	// The form's component is the form by its own rules, so a body that is
	// held to other rules is a component of its own, named for the handler.
	equal(t, "the body by the form's rules", body("/api/squads"), map[string]any{"$ref": "#/components/schemas/Squad"})
	equal(t, "the form's required fields", doc.schema("Squad", "required"), []string{"name", "seats"})
	equal(t, "the form's name", doc.schema("Squad", "properties", "name", "maxLength"), 50)
	equal(t, "the body by the handler's rules", body("/api/squads/rename"), map[string]any{"$ref": "#/components/schemas/SquadRename"})
	equal(t, "the handler's component", doc.schema("SquadRename"), map[string]any{
		"description": "A group of people with seats.",
		"type":        "object",
		"properties": map[string]any{
			"name":  map[string]any{"type": "string", "minLength": 1, "maxLength": 80},
			"seats": map[string]any{"type": "integer", "format": "int64"},
		},
		"required": []string{"name"},
	})

	term := doc.parameter("/api/squads/search", "get", "term")
	equal(t, "the parameter the form requires", term["required"], nil)
	equal(t, "the parameter's schema", term["schema"], map[string]any{"type": "string", "maxLength": 40})
	equal(t, "the parameter the handler has no rules for", doc.parameter("/api/squads/search", "get", "limit")["schema"], map[string]any{
		"type": "integer", "format": "int64", "default": 20,
	})
	equal(t, "the statuses", doc.statuses("/api/squads/search", "get"), []string{"204"})
	doc.wantWarnings()
}

// Rules that are chosen when the request arrives can't be read, and the
// form's own aren't the ones that run, so neither is documented.
func TestRulesPassedByTheHandlerThatCantBeReadAreAWarning(t *testing.T) {
	doc := documentOf(t, generator.Config{ExactLengths: true},
		post("/api/squads/spread", "fixture/handlers/inline.Spread"),
		get("/api/squads/held", "fixture/handlers/inline.Held"),
	)

	equal(t, "the body", doc.at("paths", "/api/squads/spread", "post", "requestBody", "content", "application/json", "schema"), map[string]any{"$ref": "#/components/schemas/SquadSpread"})
	equal(t, "the handler's component", doc.schema("SquadSpread"), map[string]any{
		"description": "A group of people with seats.",
		"type":        "object",
		"properties": map[string]any{
			"name":  map[string]any{"type": "string"},
			"seats": map[string]any{"type": "integer", "format": "int64"},
		},
	})
	equal(t, "the parameter whose rules are held in a variable", doc.parameter("/api/squads/held", "get", "owner")["required"], nil)
	equal(t, "the parameter whose rules are written out", doc.parameter("/api/squads/held", "get", "limit")["schema"], map[string]any{
		"type": "integer", "format": "int64", "maximum": 100,
	})
	doc.wantWarnings(
		"handlers/inline/inline.go:138: POST /api/squads/spread: the fields' rules are a list built when the request arrives, so they can't be read: the fields are documented without them",
		"handlers/inline/inline.go:152: GET /api/squads/held: this field's rules aren't a rule.Field call, so they can't be read",
	)
}

// A body held to a handler's rules is named for the type and the function
// that passes the rules, whatever else the document holds and in whatever
// order the routes are read.
func TestABodyHeldToTheHandlersRulesIsNamedForTheHandler(t *testing.T) {
	doc := documentOf(t, generator.Config{ExactLengths: true},
		post("/api/squads/retitle", "fixture/handlers/inline.Retitle"),
		get("/api/squads/retitled", "fixture/handlers/inline.Retitled"),
		post("/api/squads/rename", "fixture/handlers/inline.Rename"),
		post("/api/squads/{squad}/rename", "fixture/handlers/inline.Rename"),
		post("/api/squads/same", "fixture/handlers/inline.Same"),
		post("/api/squads", "fixture/handlers/inline.Create"),
		post("/api/squads/either", "fixture/handlers/inline.Either"),
		post("/api/squads/or", "fixture/handlers/inline.Or"),
	)
	body := func(path string) any {
		return doc.at("paths", path, "post", "requestBody", "content", "application/json", "schema")
	}
	ref := func(name string) any { return map[string]any{"$ref": "#/components/schemas/" + name} }

	// A type of the application keeps its name, though the route that
	// reads it comes after the handler's.
	equal(t, "the type of that name", doc.schema("SquadRetitle", "properties", "title", "type"), "string")
	equal(t, "the handler's body", body("/api/squads/retitle"), ref("InlineSquadRetitle"))
	equal(t, "the handler's component", doc.schema("InlineSquadRetitle", "required"), []string{"name"})

	equal(t, "one handler on two routes", body("/api/squads/{squad}/rename"), ref("SquadRename"))
	// The name is the handler's, even where its rules are the form's own:
	// a rule changed on either side doesn't rename it.
	equal(t, "rules the same as the form's", body("/api/squads/same"), ref("SquadSame"))
	equal(t, "the form", body("/api/squads"), ref("Squad"))

	// One function that passes two sets of rules has no one body to name
	// for itself, so each is written out.
	equal(t, "one of the helper's bodies", body("/api/squads/either"), map[string]any{
		"description": "A group of people with seats.",
		"type":        "object",
		"properties": map[string]any{
			"name":  map[string]any{"type": "string", "minLength": 1, "maxLength": 10},
			"seats": map[string]any{"type": "integer", "format": "int64"},
		},
		"required": []string{"name"},
	})
	equal(t, "the helper's other body", body("/api/squads/or"), map[string]any{
		"description": "A group of people with seats.",
		"type":        "object",
		"properties": map[string]any{
			"name":  map[string]any{"type": "string"},
			"seats": map[string]any{"type": "integer", "format": "int64", "minimum": 2},
		},
	})
	equal(t, "no component for the helper", doc.schema("SquadValidateSquad"), nil)
	doc.wantWarnings(
		"handlers/inline/inline.go:183: POST /api/squads/retitle: the body that Retitle validates is documented as InlineSquadRetitle, as the document has a SquadRetitle of its own: rename the function to choose its name",
	)
}

// A type that only a held body holds keeps its name too: it is the
// application's, and the body's name is the generator's choice.
func TestATypeReadOnlyThroughAHeldBodyKeepsItsName(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		post("/api/crews/appoint", "fixture/handlers/inline.Appoint"),
	)

	equal(t, "the body", doc.at("paths", "/api/crews/appoint", "post", "requestBody", "content", "application/json", "schema"),
		map[string]any{"$ref": "#/components/schemas/InlineCrewAppoint"})
	equal(t, "the field the body holds", doc.schema("InlineCrewAppoint", "properties", "deputy"),
		map[string]any{"$ref": "#/components/schemas/CrewAppoint"})
	equal(t, "the type of that name", doc.schema("CrewAppoint", "properties", "email", "type"), "string")
	doc.wantWarnings(
		"handlers/inline/inline.go:230: POST /api/crews/appoint: the body that Appoint validates is documented as InlineCrewAppoint, as the document has a CrewAppoint of its own: rename the function to choose its name",
	)
}
