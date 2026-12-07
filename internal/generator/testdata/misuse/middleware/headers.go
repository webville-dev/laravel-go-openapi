package middleware

import "go.laravel.com/web"

// Stamp marks the responses it passes on.
//
//openapi:header 401 X-Why
//openapi:header * X-Stamp
func Stamp(r *web.Request, next web.Next) *web.Response {
	return next(r)
}

// Sealed declares its header on its method.
type Sealed struct{}

// Handle lets every request through.
//
//openapi:header * X-Sealed
func (Sealed) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r)
}

// Loose guards nothing.
//
//openapi:header * X-Loose
type Loose struct{}

// Dozing is on no route.
//
//openapi:header 200 X-Typed Nope
//openapi:header teapot X-Status
type Dozing struct{}

// Handle lets every request through.
func (Dozing) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r)
}
