package routes

import (
	"fixture/handlers/generics"

	"go.laravel.com/routing"
)

// Register registers the handlers that have type parameters. The route
// table has none of the type arguments written here.
func Register(route *routing.Router) {
	route.Get("/lists", generics.List[generics.Product])
	route.Get("/many/products", generics.Many[generics.Product])
	route.Get("/many/orders", generics.Many[generics.Order])
	route.Get("/either/product", generics.Either[generics.Product])
	route.Get("/either/order", generics.Either[generics.Order])
	route.Get("/hidden", generics.Hidden[generics.Product])

	box := &generics.Box[generics.Product]{}
	route.Get("/boxes", box.Show)
	route.Get("/boxes/all", box.Open)
	route.Get("/crates/product", generics.Crate[generics.Product]{}.Show)
	route.Get("/crates/order", generics.Crate[generics.Order]{}.Show)
}
