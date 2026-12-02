// Package hidden holds routes that the document leaves out.
//
//openapi:hide
package hidden

import "go.laravel.com/web"

// Debug dumps the request.
func Debug(r *web.Request) *web.Response {
	return web.JSON(map[string]any{})
}
