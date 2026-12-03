// Package cycles has types that hold themselves without a struct between,
// and directives that name their own type: what a walk of the types alone
// would never come to the end of.
package cycles

import "go.laravel.com/web"

// Tree is a tree of named branches.
type Tree map[string]Tree

// Forest is a list of forests.
type Forest []Forest

// Shelves and Rows hold each other.
type Shelves map[string]Rows

type Rows []Shelves

// Ring is an array that points back at itself.
type Ring [1]*Ring

// Nested holds itself whatever its type argument is.
type Nested[T any] []Nested[T]

// Menu holds itself through a struct that has no name.
type Menu []struct {
	Label string `json:"label"`
	Items Menu   `json:"items,omitzero"`
}

// StoreMenu is a request that holds a Menu.
type StoreMenu struct {
	Menu Menu `json:"menu"`
}

// Ptr points at itself, and so at nothing JSON can say.
type Ptr *Ptr

// Ping and Pong point at each other.
type Ping *Pong

type Pong *Ping

// Pointed holds a pointer that never arrives.
type Pointed struct {
	Next Ptr  `json:"next"`
	Ping Ping `json:"ping"`
}

// Self says it is itself.
//
//openapi:type Self | nil
type Self any

// Chicken and Egg each say they are the other.
//
//openapi:type Egg | string
type Chicken any

//openapi:type Chicken | int
type Egg any

// Nest says it is a list of itself, which is a shape.
//
//openapi:type []Nest | string
type Nest any

// Left and Right each require a property that is their own type again.
type Left struct {
	//openapi:type Left
	Next any `json:"next"`
}

type Right struct {
	//openapi:type Right
	Next any `json:"next"`
}

// Labels holds nothing of its own type. Pair holds it three times.
type Labels map[string]string

type Pair struct {
	Left  Labels   `json:"left"`
	Right Labels   `json:"right"`
	Both  []Labels `json:"both"`
}

// ShowTree answers with a tree.
func ShowTree(*web.Request) *web.Response { return web.JSON(Tree{}) }

// ShowForest answers with a forest.
func ShowForest(*web.Request) *web.Response { return web.JSON(Forest{}) }

// ShowShelves answers with the shelves.
func ShowShelves(*web.Request) *web.Response { return web.JSON(Shelves{}) }

// ShowRows answers with the rows.
func ShowRows(*web.Request) *web.Response { return web.JSON(Rows{}) }

// ShowRing answers with a ring.
func ShowRing(*web.Request) *web.Response { return web.JSON(Ring{}) }

// ShowNested answers with nested lists.
func ShowNested(*web.Request) *web.Response { return web.JSON(Nested[int]{}) }

// SaveMenu reads a menu and answers with it.
func SaveMenu(r *web.Request) *web.Response {
	form, err := r.Validate[StoreMenu]()
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(form.Menu)
}

// ShowPointed answers with pointers to nothing.
func ShowPointed(*web.Request) *web.Response { return web.JSON(Pointed{}) }

// ShowSelf answers with a Self.
func ShowSelf(*web.Request) *web.Response {
	var self Self

	return web.JSON(struct {
		Self Self `json:"self"`
	}{self})
}

// ShowChicken answers with a Chicken.
func ShowChicken(*web.Request) *web.Response {
	var chicken Chicken

	return web.JSON(struct {
		Chicken Chicken `json:"chicken"`
	}{chicken})
}

// ShowNest answers with a Nest.
func ShowNest(*web.Request) *web.Response {
	var nest Nest

	return web.JSON(struct {
		Nest Nest `json:"nest"`
	}{nest})
}

// Either answers with a Left or a Right.
func Either(r *web.Request) *web.Response {
	if r.URL.Query().Has("left") {
		return web.JSON(Left{})
	}

	return web.JSON(Right{})
}

// ShowPair answers with a pair.
func ShowPair(*web.Request) *web.Response { return web.JSON(Pair{}) }
