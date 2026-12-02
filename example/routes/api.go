package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/apitokens"
	"app/handlers/covers"
	"app/handlers/posts"
	"app/handlers/users"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)

	route.Get("/posts", posts.Index).Name("posts.index")
	route.Get("/posts/{post:slug}", posts.Show).Name("posts.show")

	route.Middleware(auth.Via(apitokens.User)).Group(func(route *routing.Router) {
		route.Get("/me", users.Me).Name("users.me")

		route.Post("/posts", posts.Store).Name("posts.store")
		route.Patch("/posts/{post}", posts.Update).Name("posts.update")
		route.Delete("/posts/{post}", posts.Destroy).Name("posts.destroy")
		route.Post("/posts/{post}/cover", covers.Store).Name("posts.cover.store")
	})
}

// version reports the version of Laravel that the API runs on.
func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
