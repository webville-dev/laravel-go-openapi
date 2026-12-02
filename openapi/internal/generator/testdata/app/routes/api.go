// Package routes declares the fixture's routes.
package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/ping", func(r *web.Request) *web.Response {
		return web.Text("pong")
	})
}

// health says that the API is up.
func health(*web.Request) *web.Response {
	return web.JSON(map[string]bool{"ok": true})
}

var _ = health
