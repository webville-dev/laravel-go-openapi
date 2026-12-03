// Package generics has handlers with type parameters. The route table
// names one without its type arguments, as List[...].
package generics

import "go.laravel.com/web"

// List answers with a list of any one type.
func List[T any](r *web.Request) *web.Response {
	return web.JSON([]T{})
}

// Box holds a value of any one type.
type Box[T any] struct{}

// Show answers with the box's value.
func (Box[T]) Show(r *web.Request) *web.Response {
	return web.JSON(new(T))
}

var (
	_ = List[int]
	_ = Box[int]{}.Show
)
