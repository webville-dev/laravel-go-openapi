// Package unions holds structs in which one property chooses another's
// type.
package unions

import "go.laravel.com/web"

// Parcel is something in the post.
type Parcel struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	//openapi:type kind: box=Box | bag=Bag
	Contents any `json:"contents"`
}

// ParcelBase is a type of the application's own, with the name that the
// properties every Parcel has would be given.
type ParcelBase struct {
	Weight int `json:"weight"`
}

// Pair is a value and what says its type, and nothing else.
type Pair struct {
	Kind string `json:"kind"`
	//openapi:type kind: box=Box | bag=Bag
	Value any `json:"value"`
}

type Box struct {
	Width int `json:"width"`
}

type Bag struct {
	Litres int `json:"litres"`
}

// Parcels lists the parcels.
func Parcels(*web.Request) *web.Response { return web.JSON([]Parcel{}) }

// Bases lists the bases.
func Bases(*web.Request) *web.Response { return web.JSON([]ParcelBase{}) }

// Pairs lists the pairs.
func Pairs(*web.Request) *web.Response { return web.JSON([]Pair{}) }
