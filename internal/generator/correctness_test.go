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
	result, err := generator.Generate(generator.Config{Dir: dir}, []web.Route{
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
