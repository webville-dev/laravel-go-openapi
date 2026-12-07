package generics

import (
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Envelope holds one typed value.
type Envelope[T any] struct {
	Value T `json:"value"`
}

// Store validates a typed envelope with rules passed by the handler.
func Store[T Product | Order](r *web.Request) *web.Response {
	var form Envelope[T]
	if err := r.ValidateInto(&form, rule.Field(&form.Value, rule.Required)); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
