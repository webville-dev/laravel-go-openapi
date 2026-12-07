package routes

import (
	"net/http"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"fixture/handlers/closures"
	"fixture/handlers/generics"
)

// RegisterClosures registers inline handlers, inline middleware, grouped
// closures, generic factories, and honesty cases.
func RegisterClosures(route *routing.Router) {
	// func1: inline middleware returning 400 and setting X-Inline on next(r).
	route.Middleware(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if r.Header.Get("X-Inline") == "" {
			return web.Abortf(http.StatusBadRequest, "Missing X-Inline header.")
		}

		return next(r).WithHeader("X-Inline", "ok")
	})).Get("/inline-mw", func(r *web.Request) *web.Response { // func2
		return web.JSON(closures.Status{State: "inline"})
	})

	// func3: Prefix(...).Group callback with a nested handler (func3.1 / func3.func1)
	// and a depth-3 nested handler (func3.2.1).
	route.Prefix("/grouped").Group(func(route *routing.Router) {
		route.Get("/status", func(r *web.Request) *web.Response {
			return web.JSON(closures.Status{State: "grouped"})
		})
		route.Prefix("/deep").Group(func(route *routing.Router) {
			route.Get("/leaf", func(r *web.Request) *web.Response {
				return web.Text("leaf")
			})
		})
	})

	// Generic handler factories: matched per route, single-instance, and
	// unmatched fallback.
	route.Get("/closures/products", closures.ListOf[generics.Product]())
	route.Get("/closures/orders", closures.ListOf[generics.Order]())
	route.Get(dynamicPath, closures.ListOf[generics.Product]())

	route.Get("/closures/single", closures.SingleOf[generics.Product]())
	route.Get(dynamicPath, closures.EmptyOf[generics.Product]())
	route.Get("/closures/empty-order", closures.EmptyOf[generics.Order]())

	productShelf := &closures.Shelf[generics.Product]{}
	orderShelf := &closures.Shelf[generics.Order]{}
	route.Get("/closures/shelf/product", productShelf.Make())
	route.Get("/closures/shelf/order", orderShelf.Make())
}

// SettledByRegistration has a doubtful handler literal ahead of two
// registered handler closures: the registrations settle each route.
func SettledByRegistration(route *routing.Router) {
	if false {
		_ = func(r *web.Request) *web.Response {
			return web.Abort(http.StatusTeapot)
		}
	}
	route.Get("/settled/first", func(r *web.Request) *web.Response {
		return web.Abort(http.StatusPaymentRequired)
	})
	route.Get("/settled/second", func(r *web.Request) *web.Response {
		return web.Abort(http.StatusConflict)
	})
}

// DisagreeingRegistrations registers two distinct inline handlers so tests
// can feed mismatched ordinals or mismatched paths/methods.
func DisagreeingRegistrations(route *routing.Router) {
	route.Get("/disagree/alpha", func(r *web.Request) *web.Response {
		return web.Abort(http.StatusPaymentRequired)
	})
	route.Post("/disagree/beta", func(r *web.Request) *web.Response {
		return web.Abort(http.StatusConflict)
	})
}

// InitHandler is a package-level var closure (init.func1).
var InitHandler = func(r *web.Request) *web.Response {
	return web.Abort(http.StatusTeapot)
}

var initFuncHandler web.Handler

func init() {
	initFuncHandler = func(r *web.Request) *web.Response {
		return web.Abort(http.StatusTeapot)
	}
}

var _ = initFuncHandler
