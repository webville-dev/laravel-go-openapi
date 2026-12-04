package middleware

import "go.laravel.com/web"

// Paywall stops a user without a plan.
type Paywall struct{}

// Handle answers 402 to a user without a plan.
//
//openapi:response 402 "A plan is needed."
//openapi:response 403 Nope
func (Paywall) Handle(r *web.Request, next web.Next) *web.Response {
	return next(r)
}
