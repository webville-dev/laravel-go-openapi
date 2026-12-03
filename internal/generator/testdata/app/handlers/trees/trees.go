// Package trees answers with a struct that embeds a pointer to itself.
package trees

import "go.laravel.com/web"

// Node is a node of a tree. encoding/json keeps a field from the
// shallowest place it finds it, so the embedded Node adds nothing: a Node
// encodes as its name alone.
type Node struct {
	*Node
	Name string `json:"name"`
}

// Branch embeds a Leaf that embeds it back, so the cycle runs through two
// types. A Branch encodes as its label and the Leaf's size.
type Branch struct {
	*Leaf
	Label string `json:"label"`
}

// Leaf is the other half of the cycle.
type Leaf struct {
	*Branch
	Size int `json:"size"`
}

// Show answers with the root of a tree.
func Show(r *web.Request) *web.Response {
	return web.JSON(Node{Name: "root"})
}

// Branches answers with a branch.
func Branches(r *web.Request) *web.Response {
	return web.JSON(Branch{})
}
