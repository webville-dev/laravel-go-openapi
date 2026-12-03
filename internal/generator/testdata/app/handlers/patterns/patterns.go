// Package patterns checks text against regular expressions.
package patterns

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

const keyPattern = `(?i)^[A-Z][A-Z0-9]{1,9}$`

// StoreTeam names a team.
type StoreTeam struct {
	Slug  string `json:"slug"`
	Key   string `json:"key"`
	Color string `json:"color"`
	// Motto is checked line by line, which no pattern in the document says.
	Motto string `json:"motto"`
}

func (f *StoreTeam) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Slug, rule.Required, rule.Regex(`(?i)^[a-z0-9]+(?:-[a-z0-9]+)*$`)),
		rule.Field(&f.Key, rule.Regex(keyPattern)),
		rule.Field(&f.Color, rule.Regex(`\A#(?P<hex>[0-9a-fA-F]{6})\z`)),
		rule.Field(&f.Motto, rule.Regex(`(?m)^\pL+$`), rule.Regex(`^\S`), rule.Max(40)),
	)
}

// Store names a team.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreTeam]()
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(form)
}
