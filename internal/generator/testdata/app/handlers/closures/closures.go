// Package closures holds closure handlers, factories, and honesty fixtures.
package closures

import (
	"net/http"

	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"fixture/handlers/generics"
)

// Status is a simple JSON payload returned by closure handlers.
type Status struct {
	State string `json:"state"`
}

// NoteForm is a named form validated with inline rules inside a closure.
type NoteForm struct {
	Body string `json:"body"`
}

// MakeStatus returns a handler that answers with the current status.
// Its plain doc comment describes the factory, not the endpoint.
func MakeStatus(state string) web.Handler {
	return func(r *web.Request) *web.Response {
		return web.JSON(Status{State: state})
	}
}

// MakeAnnounced returns a handler documented with directives on the factory.
//
//openapi:summary Check the service status
//openapi:description Reports whether the service is ready.
//openapi:tag Status
//openapi:response 503 "The service is starting up."
//openapi:header 200 X-Ready-Mode "The readiness mode."
//openapi:deprecated Use /api/v2/status.
func MakeAnnounced() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.JSON(Status{State: "ready"})
	}
}

// MakeHidden returns a handler left out of the document.
//
//openapi:hide
func MakeHidden() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.NoContent()
	}
}

// MakeInlineForm validates a named struct with rule.Field inside a closure.
func MakeInlineForm() web.Handler {
	return func(r *web.Request) *web.Response {
		var form NoteForm
		if err := r.ValidateInto(&form, rule.Field(&form.Body, rule.Required, rule.Max(80))); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	}
}

// FactoryMethod is a receiver whose method returns a closure handler.
type FactoryMethod struct{}

// Make returns a handler closure from a pointer method.
func (*FactoryMethod) Make() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.JSON(Status{State: "method"})
	}
}

// ListOf returns a handler that lists values of type T.
func ListOf[T any]() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.JSON([]T{})
	}
}

// SingleOf returns a handler used with a single type argument.
func SingleOf[T any]() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.JSON(new(T))
	}
}

// EmptyOf returns a handler whose closure never uses its type parameter.
func EmptyOf[T any]() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.NoContent()
	}
}

// Shelf is a generic receiver with a handler factory method.
type Shelf[T any] struct{}

// Make returns a handler that answers with the shelf's item.
func (*Shelf[T]) Make() web.Handler {
	return func(r *web.Request) *web.Response {
		return web.JSON(new(T))
	}
}

// Wrap is a handler decorator that shares one closure across wrapped routes.
func Wrap(h web.Handler) web.Handler {
	return func(r *web.Request) *web.Response {
		if r.Header.Get("X-Block") != "" {
			return web.Abort(http.StatusTeapot)
		}

		return h(r)
	}
}

// AmbiguousHandlers has a doubtful handler closure ahead of two live ones,
// none of which are registered directly on a router.
func AmbiguousHandlers() (web.Handler, web.Handler) {
	if false {
		_ = func(r *web.Request) *web.Response {
			return web.Abort(http.StatusTeapot)
		}
	}
	first := func(r *web.Request) *web.Response {
		return web.Abort(http.StatusPaymentRequired)
	}
	second := func(r *web.Request) *web.Response {
		return web.Abort(http.StatusConflict)
	}

	return first, second
}

// WrongShape contains only a non-handler closure.
func WrongShape() func(int) int {
	return func(n int) int { return n + 1 }
}

// DeadAfterTerminators exercises dead closures after return, goto, break,
// continue, and panic in their blocks.
func DeadAfterReturn(cond bool) (web.Handler, web.Handler) {
	if cond {
		return nil, nil
		_ = func(r *web.Request) *web.Response { return web.Abort(http.StatusTeapot) }
	}
	return func(r *web.Request) *web.Response { return web.Abort(http.StatusPaymentRequired) },
		func(r *web.Request) *web.Response { return web.Abort(http.StatusConflict) }
}

func DeadAfterPanic(cond bool) (web.Handler, web.Handler) {
	if cond {
		panic("unreachable")
		_ = func(r *web.Request) *web.Response { return web.Abort(http.StatusTeapot) }
	}
	return func(r *web.Request) *web.Response { return web.Abort(http.StatusPaymentRequired) },
		func(r *web.Request) *web.Response { return web.Abort(http.StatusConflict) }
}

func DeadAfterGoto(cond bool) (web.Handler, web.Handler) {
	if cond {
		goto end
		_ = func(r *web.Request) *web.Response { return web.Abort(http.StatusTeapot) }
	}
end:
	return func(r *web.Request) *web.Response { return web.Abort(http.StatusPaymentRequired) },
		func(r *web.Request) *web.Response { return web.Abort(http.StatusConflict) }
}

func DeadAfterBreak(cond bool) (web.Handler, web.Handler) {
	for cond {
		break
		_ = func(r *web.Request) *web.Response { return web.Abort(http.StatusTeapot) }
	}
	return func(r *web.Request) *web.Response { return web.Abort(http.StatusPaymentRequired) },
		func(r *web.Request) *web.Response { return web.Abort(http.StatusConflict) }
}

func DeadAfterContinue(cond bool) (web.Handler, web.Handler) {
	for cond {
		continue
		_ = func(r *web.Request) *web.Response { return web.Abort(http.StatusTeapot) }
	}
	return func(r *web.Request) *web.Response { return web.Abort(http.StatusPaymentRequired) },
		func(r *web.Request) *web.Response { return web.Abort(http.StatusConflict) }
}

// NamedFunc1 has a real method literally named func1.
type NamedFunc1 struct{}

// func1 answers with a status as an ordinary method, not a closure.
func (*NamedFunc1) func1(r *web.Request) *web.Response {
	return web.JSON(Status{State: "real-method"})
}

// Keep unexported method referenced in the package.
var _ = (*NamedFunc1).func1
var _ = generics.Product{}
