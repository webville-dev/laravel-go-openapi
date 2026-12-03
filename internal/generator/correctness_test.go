package generator_test

import (
	"path/filepath"
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// rule.Confirmed reads <field>_confirmation from the request, which no
// field of the form declares: a client built from the document must still
// send it.
func TestConfirmedDocumentsTheConfirmationField(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		post("/api/accounts", "fixture/handlers/accounts.Store"),
		post("/api/accounts/email", "fixture/handlers/accounts.Update"),
	)

	// A required field is always checked, so its confirmation is required.
	equal(t, "password_confirmation", doc.schema("Register", "properties", "password_confirmation"), map[string]any{
		"description": "Must match `password`.",
		"format":      "password",
		"type":        "string",
	})
	equal(t, "Register's required fields", doc.schema("Register", "required"), []string{"email", "password", "password_confirmation"})
	equal(t, "password's x-rules", doc.schema("Register", "properties", "password", "x-rules"), []string{"password", "confirmed"})

	// An optional field is only checked when it has a value, and only then
	// is its confirmation read.
	equal(t, "pin_confirmation", doc.schema("Register", "properties", "pin_confirmation"), map[string]any{
		"description": "Must match `pin`. Required when `pin` has a value.",
		"format":      "int64",
		"type":        "integer",
	})

	// A confirmation that the form declares keeps its own schema.
	equal(t, "email_confirmation's description", doc.schema("ChangeEmail", "properties", "email_confirmation", "description"),
		"The address again.\n\nMust be at most 254 characters, not counting surrounding whitespace.")
	equal(t, "ChangeEmail's required fields", doc.schema("ChangeEmail", "required"), nil)
}

// An integer says nothing of what it means, so a client generator names
// an integer enum's members NUMBER_0 or N0 unless the document gives the
// constants' names.
func TestIntegerEnumsNameTheirValues(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/members/{member}", "fixture/handlers/levels.Show"),
		post("/api/members/{member}/level", "fixture/handlers/levels.Update"),
	)

	// The type's name is left off, as the enum's own name already says it,
	// and a second constant of a value doesn't list the value again.
	equal(t, "Level's values", doc.schema("Level", "enum"), []int{0, 1, 2})
	equal(t, "Level's names", doc.schema("Level", "x-enum-varnames"), []string{"Guest", "Member", "Admin"})
	// A name can't start with a digit, so these are kept whole.
	equal(t, "Tier's names", doc.schema("Tier", "x-enum-varnames"), []string{"Tier1", "Tier2"})
	// A string's value is its own name.
	equal(t, "Grade's names", doc.schema("Grade", "x-enum-varnames"), nil)

	// The values a rule picks from the enum keep their names.
	equal(t, "level's values", doc.schema("Promote", "properties", "level", "enum"), []int{1, 2})
	equal(t, "level's names", doc.schema("Promote", "properties", "level", "x-enum-varnames"), []string{"Member", "Admin"})
}

// A map written out in the handler has the keys it is written with,
// whatever the type of its values.
func TestATypedMapLiteralDocumentsItsKeys(t *testing.T) {
	doc := documentOf(t, generator.Config{}, post("/api/accounts", "fixture/handlers/accounts.Store"))

	equal(t, "the 201's schema", doc.at("paths", "/api/accounts", "post", "responses", "201", "content", "application/json", "schema"), map[string]any{
		"properties": map[string]any{"email": map[string]any{"type": "string"}},
		"required":   []string{"email"},
		"type":       "object",
	})
}

// Two types of one name in different packages can't share a component.
// The second is named with its package, and the clash is reported.
func TestATypeWhoseNameIsTakenIsNamedWithItsPackage(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		post("/api/members/{member}/role", "fixture/handlers/members.Update"),
		post("/api/teams/{team}/members/{member}/role", "fixture/handlers/teammembers.Update"),
		get("/api/members/{member}/profile", "fixture/handlers/members.Show"),
		post("/api/members/{member}/profile", "fixture/handlers/members.Edit"),
	)

	body := func(path string) any {
		return doc.at("paths", path, "post", "requestBody", "content", "application/json", "schema", "$ref")
	}
	equal(t, "the organization's form", body("/api/members/{member}/role"), "#/components/schemas/ChangeRole")
	equal(t, "the team's form", body("/api/teams/{team}/members/{member}/role"), "#/components/schemas/TeammembersChangeRole")
	equal(t, "the organization's roles", doc.schema("ChangeRole", "properties", "role", "enum"), []string{"owner", "member"})
	equal(t, "the team's roles", doc.schema("TeammembersChangeRole", "properties", "role", "enum"), []string{"lead", "member"})
	equal(t, "ChangeRoleInput", doc.schema("ChangeRoleInput"), nil)

	// One type that is both written and read is no clash: what it requires
	// of a request isn't what a response holds.
	equal(t, "the profile's form", body("/api/members/{member}/profile"), "#/components/schemas/ProfileInput")
	if doc.schema("Profile") == nil {
		t.Error("the response's Profile has no component")
	}

	doc.wantWarnings("fixture/handlers/teammembers.ChangeRole is documented as TeammembersChangeRole, as fixture/handlers/members.ChangeRole is already ChangeRole: rename one of the types to choose their names")

	// The document says all the code does, so --strict lets the clash pass.
	dir, _ := filepath.Abs("testdata/app")
	result, err := generator.Generate(withDefaults(generator.Config{Dir: dir}), []web.Route{
		post("/api/members/{member}/role", "fixture/handlers/members.Update"),
		post("/api/teams/{team}/members/{member}/role", "fixture/handlers/teammembers.Update"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Warnings) != 1 || !result.Warnings[0].Advisory {
		t.Errorf("the warnings are %+v, want the one clash, marked advisory", result.Warnings)
	}
}

// A path parameter that the handler parses as a number is one, whether
// r.PathInt or strconv reads it.
func TestStrconvTypesAPathParameter(t *testing.T) {
	const path = "/api/numbers/{wide}/{narrow}/{tiny}/{count}/{plain}/{hex}/{loose}"
	doc := documentOf(t, generator.Config{}, get(path, "fixture/handlers/numbers.Show"))

	for name, want := range map[string]map[string]any{
		"wide":   {"type": "integer", "format": "int64"},
		"narrow": {"type": "integer", "format": "int32"},
		"tiny":   {"type": "integer", "minimum": -128, "maximum": 127},
		"count":  {"type": "integer", "minimum": 0, "maximum": 65535},
		"plain":  {"type": "integer", "format": "int64"},
		"hex":    {"type": "string"},
		"loose":  {"type": "string"},
	} {
		equal(t, name+"'s schema", doc.parameter(path, "get", name)["schema"], want)
	}
	doc.wantWarnings()
}

// A rule that JSON Schema has a keyword for is written with it, and one
// that it can only say of some fields is listed by name on the others.
func TestNamedRulesAreWrittenAsKeywords(t *testing.T) {
	doc := documentOf(t, generator.Config{}, post("/api/devices", "fixture/handlers/formats.Store"))
	property := func(name string) any { return doc.schema("Device", "properties", name) }

	for name, want := range map[string]map[string]any{
		"v4":   {"type": "string", "format": "ipv4"},
		"v6":   {"type": "string", "format": "ipv6"},
		"day":  {"type": "string", "format": "date"},
		"seen": {"type": "string", "format": "date-time"},
		"key":  {"type": "string", "contentEncoding": "base64"},
		// Either kind of address has no one format, and a MAC address is
		// whatever Go's net.ParseMAC reads.
		"any": {"type": "string", "x-rules": []string{"ip"}},
		"mac": {"type": "string", "x-rules": []string{"mac_address"}},

		"ulid":   {"type": "string", "pattern": "^[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}$"},
		"handle": {"type": "string", "pattern": `^[\p{L}\p{M}\p{N}]+$`},
		"pin":    {"type": "string", "pattern": "^[0-9]{4}$"},
		"code":   {"type": "string", "pattern": "^[0-9]{6,8}$"},
		"short":  {"type": "string", "pattern": "^[0-9]{1,3}$"},
		"long":   {"type": "string", "pattern": "^[0-9]{10,}$"},
		"serial": {"type": "string", "pattern": `^(?:SN-|sn\.)`},
		"path":   {"type": "string", "pattern": `\.(?:txt|md)$`},
		// No pattern says what text doesn't end with, and digits are counted
		// in text, not in a number.
		"file":    {"type": "string", "x-rules": []string{"doesnt_end_with:.exe"}},
		"version": {"type": "integer", "format": "int64", "x-rules": []string{"digits:2"}},

		// A length beside a named rule's pattern is plain, as it is beside a
		// Regex: two patterns would need an allOf.
		"name":  {"type": "string", "pattern": `^[\p{L}\p{M}]+$`, "minLength": 1, "maxLength": 40},
		"label": {"type": "string", "pattern": `^[\x00-\x7F]*$`, "minLength": 2, "maxLength": 20},
		// A field has one pattern: its own, and the rest by name.
		"both": {
			"type": "string", "pattern": "^[a-z]", "x-rules": []string{"alpha_num", "ulid"},
			"description": "Has a pattern of its own, so the named rule beside it is listed.",
		},

		// Present must be sent, and may be null. Filled may be left out, and
		// can't be null or empty.
		"note": {"type": []string{"string", "null"}},
		"tags": {"type": "array", "minItems": 1, "items": map[string]any{"type": "string", "pattern": `^[\p{L}\p{M}]+$`}},
		"options": {
			"type": "object", "additionalProperties": map[string]any{"type": "string"}, "minProperties": 1,
			"required": []string{"theme"}, "propertyNames": map[string]any{"enum": []string{"theme", "locale"}},
		},

		"terms":    {"type": "boolean", "enum": []bool{true}},
		"tracking": {"type": "boolean", "enum": []bool{false}},
		"consent":  {"type": "string", "enum": []string{"yes", "on", "1", "true"}},

		// A sized integer holds no more than its size, whatever a rule says.
		"tiny":   {"type": "integer", "minimum": -128, "maximum": 127},
		"small":  {"type": "integer", "minimum": -32768, "maximum": 32767},
		"medium": {"type": "integer", "format": "int32"},
		"byte":   {"type": "integer", "minimum": 0, "maximum": 255},
		"port":   {"type": "integer", "minimum": 0, "maximum": 65535},
		"count":  {"type": "integer", "minimum": 0, "maximum": 4294967295},
		"total":  {"type": "integer", "minimum": 0},
		"level":  {"type": "integer", "minimum": 1, "maximum": 255},
	} {
		equal(t, name, property(name), want)
	}

	owner := property("owner").(map[string]any)
	equal(t, "owner's type", owner["type"], "string")
	equal(t, "owner's minLength", owner["minLength"], 1)

	equal(t, "the required fields", doc.schema("Device", "required"), []string{"name", "note", "terms", "tracking", "consent"})
	equal(t, "a response's sized integer", doc.schema("Reading", "properties", "drift"), map[string]any{"type": "integer", "minimum": -32768, "maximum": 32767})
	doc.wantWarnings()
}

// oneOf asks that a value match exactly one schema, so it is only written
// for shapes that no response can match two of. The rest are anyOf.
func TestSeveralShapesOfOneStatusAreOneOfOnlyWhenTheyCantOverlap(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		get("/api/shapes/overlapping", "fixture/handlers/shapes.Overlapping"),
		get("/api/shapes/apart", "fixture/handlers/shapes.Apart"),
		get("/api/shapes/lists", "fixture/handlers/shapes.Lists"),
		get("/api/shapes/kinds", "fixture/handlers/shapes.Kinds"),
		get("/api/shapes/loose", "fixture/handlers/shapes.Loose"),
	)

	for path, want := range map[string]string{
		// A Detail has every property that a Summary requires.
		"/api/shapes/overlapping": "anyOf",
		// Each requires a property the other never has.
		"/api/shapes/apart": "oneOf",
		// An empty list is a list of either.
		"/api/shapes/lists": "anyOf",
		// Text is never an object.
		"/api/shapes/kinds": "oneOf",
		// A map of any keys could hold a receipt's.
		"/api/shapes/loose": "anyOf",
	} {
		schema, _ := doc.at("paths", path, "get", "responses", "200", "content", "application/json", "schema").(map[string]any)
		if alternatives, _ := schema[want].([]any); len(schema) != 1 || len(alternatives) != 2 {
			t.Errorf("%s answers with %v, want two schemas under %s", path, schema, want)
		}
	}
}

// Bind checks only that each value fits its field, so its request isn't
// held to the form's rules. The validated form keeps the type's name,
// whichever handler is read first.
func TestBindIsDocumentedWithoutTheFormsRules(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		post("/api/drafts", "fixture/handlers/drafts.Save"),
		post("/api/drafts/auto", "fixture/handlers/drafts.Autosave"),
		post("/api/drafts/publish", "fixture/handlers/drafts.Publish"),
		post("/api/drafts/notes", "fixture/handlers/drafts.Remark"),
	)
	body := func(path string) any {
		return doc.at("paths", path, "post", "requestBody", "content", "application/json", "schema", "$ref")
	}

	equal(t, "the validated body", body("/api/drafts/publish"), "#/components/schemas/Draft")
	equal(t, "the validated form's required fields", doc.schema("Draft", "required"), []string{"title", "slug"})
	equal(t, "the validated slug", doc.schema("Draft", "properties", "slug"), map[string]any{
		"type": "string", "minLength": 1, "pattern": `^[\p{L}\p{M}\p{N}\-_]+$`, "x-rules": []string{"unique:posts,slug"},
	})
	equal(t, "the validated place", doc.schema("Draft", "properties", "place", "$ref"), "#/components/schemas/Place")
	equal(t, "the validated statuses", doc.statuses("/api/drafts/publish", "post"), []string{"204", "403", "422"})

	equal(t, "the bound body", body("/api/drafts"), "#/components/schemas/DraftUnvalidated")
	equal(t, "the body bound into a variable", body("/api/drafts/auto"), "#/components/schemas/DraftUnvalidated")
	equal(t, "the bound form", doc.schema("DraftUnvalidated"), map[string]any{
		"description": "A post being written.",
		"type":        "object",
		"properties": map[string]any{
			"title":  map[string]any{"type": "string"},
			"slug":   map[string]any{"type": "string"},
			"views":  map[string]any{"type": "integer", "format": "int64"},
			"teaser": map[string]any{"type": []string{"string", "null"}},
			// A struct with rules of its own is bound without them too, and
			// one with none has the one component.
			"place": map[string]any{"$ref": "#/components/schemas/PlaceUnvalidated"},
			"tags":  map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Tag"}},
		},
	})
	equal(t, "the bound place's required fields", doc.schema("PlaceUnvalidated", "required"), nil)
	// A value that doesn't fit its field is still a 422, and Authorize is
	// Validate's to call.
	equal(t, "the bound statuses", doc.statuses("/api/drafts", "post"), []string{"204", "422"})

	// A form that nothing would validate has no second component.
	equal(t, "the body with no rules", body("/api/drafts/notes"), "#/components/schemas/Note")
	equal(t, "NoteUnvalidated", doc.schema("NoteUnvalidated"), nil)
	doc.wantWarnings()
}

func named(name string, route web.Route) web.Route {
	route.Name = name

	return route
}

// Every operation has an ID of its own. A route's name is its ID before
// any handler's is, the method tells two routes of one handler apart, and
// what is still taken after that is numbered and reported.
func TestOperationIDsAreUnique(t *testing.T) {
	doc := documentOf(t, generator.Config{},
		// One handler on three routes of one method.
		get("/api/a", "fixture/handlers/shapes.Apart"),
		get("/api/b", "fixture/handlers/shapes.Apart"),
		get("/api/c", "fixture/handlers/shapes.Apart"),
		// A handler whose ID a later route is named.
		get("/api/members/{member}", "fixture/handlers/levels.Show"),
		named("levels.show", get("/api/levels", "fixture/handlers/shapes.Lists")),
		// A route named what the method would make of another's ID.
		get("/api/d", "fixture/handlers/shapes.Kinds"),
		get("/api/e", "fixture/handlers/shapes.Kinds"),
		named("shapes.kinds.get", get("/api/f", "fixture/handlers/shapes.Overlapping")),
		// One route with two methods, as before.
		named("drafts.save", web.Route{URI: "/api/drafts", Methods: []string{"PUT", "PATCH"}, Handler: "fixture/handlers/drafts.Save", JSON: true}),
	)

	seen := map[string]string{}
	for path, item := range doc.at("paths").(map[string]any) {
		for method, op := range item.(map[string]any) {
			id, _ := op.(map[string]any)["operationId"].(string)
			if other, ok := seen[id]; ok || id == "" {
				t.Errorf("%s %s has the operation ID %q, as %s has", method, path, id, other)
			}
			seen[id] = method + " " + path
		}
	}
	for id, want := range map[string]string{
		"shapes.apart":       "get /api/a",
		"shapes.apart.get":   "get /api/b",
		"shapes.apart.get.2": "get /api/c",
		"levels.show":        "get /api/levels",
		"levels.show.get":    "get /api/members/{member}",
		"shapes.kinds":       "get /api/d",
		"shapes.kinds.get":   "get /api/f",
		"shapes.kinds.get.2": "get /api/e",
		"drafts.save":        "put /api/drafts",
		"drafts.save.patch":  "patch /api/drafts",
	} {
		if seen[id] != want {
			t.Errorf("%s is the ID of %q, want of %q", id, seen[id], want)
		}
	}

	doc.wantWarnings(
		"GET /api/c: the operation ID shapes.apart.get is GET /api/b's, so this one is shapes.apart.get.2",
		"GET /api/e: the operation ID shapes.kinds.get is GET /api/f's, so this one is shapes.kinds.get.2",
	)
}
