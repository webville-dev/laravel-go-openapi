// Package members manages who belongs to an organization.
package members

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// ChangeRole gives a member of an organization another role.
type ChangeRole struct {
	Role string `json:"role"`
}

func (f *ChangeRole) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Role, rule.Required, rule.In("owner", "member")))
}

// Update gives a member another role.
func Update(r *web.Request) *web.Response {
	if _, err := r.Validate[ChangeRole](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Profile is what a member shows of themselves.
type Profile struct {
	Name string `json:"name"`
}

func (f *Profile) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required))
}

// Show answers with a member's profile.
func Show(r *web.Request) *web.Response {
	return web.JSON(Profile{})
}

// Edit changes a member's profile.
func Edit(r *web.Request) *web.Response {
	if _, err := r.Validate[Profile](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
