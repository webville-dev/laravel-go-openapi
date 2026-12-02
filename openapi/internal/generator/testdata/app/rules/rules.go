// Package rules is the fixture's own validation rules.
package rules

import (
	"context"

	"go.laravel.com/validation"
)

// Slug passes text made of lowercase letters, digits, and dashes.
type Slug struct{}

func (Slug) Validate(ctx context.Context, field validation.Field) error { return nil }

// NoProfanity is a rule kept in a variable.
var NoProfanity validation.Rule = Slug{}

// Longer returns a rule built by a function.
func Longer(than int) validation.Rule { return Slug{} }
