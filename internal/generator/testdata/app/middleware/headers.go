package middleware

import (
	"net/http"

	"go.laravel.com/web"
)

// Stamp marks the response it passes on, which it holds in a variable.
func Stamp(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	res.Header.Set("X-Stamped", "1")

	return res
}

// Sometimes marks the response on one of its two ways through.
func Sometimes(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Skip") != "" {
		return next(r)
	}

	return next(r).WithHeader("X-Sometimes", "1")
}

// Closed turns requests away with a header of its own.
func Closed(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Open") == "" {
		return web.Abort(http.StatusServiceUnavailable).WithHeader("Retry-After", "60")
	}

	return next(r)
}

// Metered counts what a tenant uses, where the generator can't see.
//
//openapi:response 402 "The plan is used up."
//openapi:header 402 X-Plan "The plan that ran out."
//openapi:header * X-Tenant "The tenant the request was counted under."
type Metered struct {
	count func(r *web.Request, next web.Next) *web.Response
}

func (m Metered) Handle(r *web.Request, next web.Next) *web.Response {
	return m.count(r, next)
}
