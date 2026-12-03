// Package shapes answers one status with more than one shape.
package shapes

import "go.laravel.com/web"

// Summary is an order in a list.
type Summary struct {
	ID int64 `json:"id"`
}

// Detail is an order in full.
type Detail struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// Receipt is what a paid order answers with.
type Receipt struct {
	Total int64 `json:"total"`
}

// Refusal is what an unpaid order answers with.
type Refusal struct {
	Reason string `json:"reason"`
}

// Overlapping answers with an order in brief or in full. Every Detail has
// all that a Summary must have.
func Overlapping(r *web.Request) *web.Response {
	if r.URL.Query().Has("full") {
		return web.JSON(Detail{})
	}

	return web.JSON(Summary{})
}

// Apart answers with one of two shapes that share nothing.
func Apart(r *web.Request) *web.Response {
	if r.URL.Query().Has("paid") {
		return web.JSON(Receipt{})
	}

	return web.JSON(Refusal{})
}

// Lists answers with a list of one shape or of another. An empty list is
// both.
func Lists(r *web.Request) *web.Response {
	if r.URL.Query().Has("paid") {
		return web.JSON([]Receipt{})
	}

	return web.JSON([]Refusal{})
}

// Kinds answers with text or with an object.
func Kinds(r *web.Request) *web.Response {
	if r.URL.Query().Has("paid") {
		return web.JSON("paid")
	}

	return web.JSON(map[string]bool{"paid": false})
}

// Open answers with a shape or with a map of anything, which could hold
// the shape's fields.
func Open(r *web.Request, extra map[string]int) *web.Response {
	if r.URL.Query().Has("paid") {
		return web.JSON(Receipt{})
	}

	return web.JSON(extra)
}

// Loose answers with a map of numbers or a receipt.
func Loose(r *web.Request) *web.Response {
	return Open(r, nil)
}
