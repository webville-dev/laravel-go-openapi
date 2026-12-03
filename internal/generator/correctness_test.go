package generator_test

import (
	"testing"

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
