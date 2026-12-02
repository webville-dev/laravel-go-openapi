// Package links answers the links that emails carry.
package links

import (
	"go.laravel.com/auth"
	"go.laravel.com/web"

	"fixture/models"
)

// Verify marks the user's email address as verified.
func Verify(r *web.Request) *web.Response {
	user, err := auth.VerifyEmail[models.User](r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}

// Resend sends the link again, and reads no signature.
func Resend(r *web.Request) *web.Response {
	return web.NoContent()
}

// Window is a query string with an expires of its own.
type Window struct {
	// Expires is when the caller stops waiting.
	Expires int64 `json:"expires"`
}

// Unsubscribe is behind a signed link.
func Unsubscribe(r *web.Request) *web.Response {
	if _, err := r.Query[Window](); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
