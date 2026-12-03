// Package teammembers manages who belongs to a team.
package teammembers

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// ChangeRole gives a member of a team another role.
type ChangeRole struct {
	Role string `json:"role"`
}

func (f *ChangeRole) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Role, rule.Required, rule.In("lead", "member")))
}

// Update gives a member another role.
func Update(r *web.Request) *web.Response {
	if _, err := r.Validate[ChangeRole](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
