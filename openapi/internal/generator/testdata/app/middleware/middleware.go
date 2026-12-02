// Package middleware guards the fixture's routes.
package middleware

import (
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"fixture/models"
)

// RequireStaff lets only the support team through.
type RequireStaff struct{}

func (RequireStaff) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Staff") == "" {
		return web.Abortf(http.StatusForbidden, "Only staff may do this.")
	}
	// A middleware's reads and the responses it passes on aren't its own.
	if _, err := r.Query[struct{ Trace string }](); err != nil {
		return web.Fail(err)
	}

	return next(r).WithHeader("X-Staff", "1")
}

// Tenant finds the tenant every request belongs to.
type Tenant struct{ Header string }

func (t *Tenant) Handle(r *web.Request, next web.Next) *web.Response {
	if _, err := model.Query[models.User]().WhereEq("email", r.Header.Get(t.Header)).First(r); err != nil {
		return web.Fail(err)
	}

	return next(r)
}

// Maintenance turns every request away while the fixture is being worked on.
func Maintenance(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Bypass") == "" {
		return web.Abort(http.StatusServiceUnavailable)
	}

	return next(r)
}

// Limit builds a middleware when the routes are registered, which the route
// table can't name.
func Limit(n int) web.Middleware {
	return web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if n == 0 {
			return web.Abort(http.StatusTooManyRequests)
		}

		return next(r)
	})
}

// Quota turns a tenant away once it has used its allowance.
//
//openapi:response 429 "The tenant is over its quota."
type Quota struct {
	over func(r *web.Request) *web.Response
}

func (q Quota) Handle(r *web.Request, next web.Next) *web.Response {
	if res := q.over(r); res != nil {
		return res
	}

	return next(r)
}
