package middleware

import "go.laravel.com/web"

// Idle is on no route.
//
//openapi:response 400 Nope
//openapi:response 401 models.User
//openapi:response 402 "fixture/nowhere".User
//openapi:response 204 Gone
//openapi:response 302 @error
//openapi:response 403
func Idle(r *web.Request, next web.Next) *web.Response {
	return next(r)
}

// Gone is the body that Idle's directive names.
type Gone struct{}

// Asleep is on no route.
//
//openapi:response 409 Nope
//openapi:response 410 Gone
type Asleep struct{}

// Handle lets every request through.
func (Asleep) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r)
}
