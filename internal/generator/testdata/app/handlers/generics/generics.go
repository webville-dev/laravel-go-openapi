// Package generics has handlers with type parameters. The route table
// names one without its type arguments, as List[...], so which types a
// route's handler has is read from where the application uses it: see
// Register in the routes package.
package generics

import "go.laravel.com/web"

// Product is something for sale.
type Product struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Order is a sale.
type Order struct {
	ID    int64 `json:"id"`
	Total int64 `json:"total"`
}

// List answers with a list of any one type. The application uses it with
// one.
func List[T any](r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// Many answers with a list of any one type. The application uses it with
// two.
func Many[T any](r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// Either answers with one of the two types it can have. The application
// uses it with both.
func Either[T Product | Order](r *web.Request) *web.Response {
	return web.JSON(new(T))
}

// Unused answers with a list of any one type. The application's source
// never says which.
func Unused[T any](r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// Hidden is left out of the document.
//
//openapi:hide
func Hidden[T any](r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// Box holds a value of any one type. The application uses it with one.
type Box[T any] struct{}

// Show answers with the box's value.
func (Box[T]) Show(r *web.Request) *web.Response {
	return web.JSON(new(T))
}

// Open answers with all that the box holds.
func (*Box[T]) Open(r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// Crate holds a value of any one type. The application uses it with two.
type Crate[T any] struct{}

// Show answers with the crate's value.
func (Crate[T]) Show(r *web.Request) *web.Response {
	return web.JSON(new(T))
}

// Open answers with all that the crate holds.
func (*Crate[T]) Open(r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// ShowOrder answers with a crate's order: a function without type
// parameters, which says the crate's type where it calls it.
func ShowOrder(r *web.Request) *web.Response {
	return Crate[Order]{}.Show(r)
}

// OpenOrders answers with a crate's orders, through a pointer.
func OpenOrders(r *web.Request) *web.Response {
	return (&Crate[Order]{}).Open(r)
}

// ListOrders answers with the orders, as Many lists them.
func ListOrders(r *web.Request) *web.Response {
	return Many[Order](r)
}
