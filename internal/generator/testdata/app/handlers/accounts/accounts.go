// Package accounts registers users and changes what they sign in with.
package accounts

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Register opens an account.
type Register struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	// PIN unlocks the account on a shared device.
	PIN *int `json:"pin"`
}

func (f *Register) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required, rule.Password.Min(12), rule.Confirmed),
		rule.Field(&f.PIN, rule.Confirmed),
	)
}

// Store opens an account.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Register]()
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]string{"email": form.Email})
}

// ChangeEmail moves an account to another address, which is typed twice.
type ChangeEmail struct {
	Email validation.Sometimes[string] `json:"email"`
	// EmailConfirmation is the address again.
	EmailConfirmation string `json:"email_confirmation"`
}

func (f *ChangeEmail) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Confirmed),
		rule.Field(&f.EmailConfirmation, rule.Max(254)),
	)
}

// Update moves an account to another address.
func Update(r *web.Request) *web.Response {
	if _, err := r.Validate[ChangeEmail](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
