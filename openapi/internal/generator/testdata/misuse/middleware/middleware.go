// Package middleware guards the routes.
package middleware

import "go.laravel.com/web"

// Gate lets some requests through.
//
//openapi:summary Guard the route
//openapi:response 403 "Not allowed."
func Gate(r *web.Request, next web.Next) *web.Response {
	return next(r)
}

// Unused guards nothing.
//
//openapi:response 403
type Unused struct{}
