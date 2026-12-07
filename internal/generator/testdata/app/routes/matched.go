package routes

import (
	"net/http"

	"fixture/handlers/generics"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

var (
	dynamicPath    = "/dynamic"
	dynamicPrefix  = "/dyn"
	dynamicMethods = []string{http.MethodGet}
)

// RegisterMatched registers generic handlers through Match, Prefix/Group
// chains, non-constant paths, helpers, variables, and ambiguous pairs.
func RegisterMatched(route *routing.Router) {
	route.Match([]string{http.MethodGet, http.MethodPost}, "/match", generics.Many[generics.Product])
	route.Put("/match", generics.Many[generics.Order])
	route.Match([]string{"patch"}, "/match/lower", generics.Many[generics.Order])

	route.Prefix("/a").Name("a.").Group(func(route *routing.Router) {
		route.Get("/items", generics.Many[generics.Product])
	})
	route.Prefix("/b").Group(func(route *routing.Router) {
		route.Get("/items", generics.Many[generics.Order])
		route.Prefix("/nested").Group(func(route *routing.Router) {
			route.Get("/items", generics.Many[generics.Product])
		})
	})

	route.Prefix("slashed/").Get("items/", generics.Many[generics.Product])
	route.Prefix("/rootonly").Get("/", generics.Many[generics.Product])

	route.Prefix("/outer").Prefix(dynamicPrefix).Get("/stop", generics.Many[generics.Product])
	route.Prefix("/outer").Get("/stop", generics.Many[generics.Order])

	route.Prefix("/reassigned").Group(func(r *routing.Router) {
		r = r.Prefix("/inner")
		r.Get("/rebound", generics.Many[generics.Product])
	})

	productCrate := &generics.Crate[generics.Product]{}
	orderCrate := &generics.Crate[generics.Order]{}
	route.Get("/crates/open/product", productCrate.Open)
	route.Get("/crates/open/order", orderCrate.Open)

	route.Get(dynamicPath, generics.Many[generics.Product])
	route.Match(dynamicMethods, "/dynamic-methods", generics.Many[generics.Product])
	registerViaHelper(route, "/via-helper", generics.Many[generics.Order])
	held := generics.Many[generics.Product]
	route.Get("/via-var", held)

	route.Post("/envelopes/product", generics.Store[generics.Product])
	route.Post("/envelopes/order", generics.Store[generics.Order])
}

// FirstAmbiguous registers Many[Product] at /shared without a visible prefix.
func FirstAmbiguous(route *routing.Router) {
	route.Get("/shared", generics.Many[generics.Product])
}

// SecondAmbiguous registers Many[Order] at /shared without a visible prefix.
func SecondAmbiguous(route *routing.Router) {
	route.Get("/shared", generics.Many[generics.Order])
}

// FirstDuplicate registers Many[Product] at /same.
func FirstDuplicate(route *routing.Router) {
	route.Get("/same", generics.Many[generics.Product])
}

// SecondDuplicate registers the same types as FirstDuplicate at /same.
func SecondDuplicate(route *routing.Router) {
	route.Get("/same", generics.Many[generics.Product])
}

func registerViaHelper(route *routing.Router, uri string, handler web.Handler) {
	route.Get(uri, handler)
}
