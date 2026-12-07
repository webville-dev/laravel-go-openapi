package misuse

import "go.laravel.com/web"

// Headed gets its header directives wrong.
//
//openapi:header ok X-Status
//openapi:header 99 X-Status
//openapi:header 200
//openapi:header 200 X(Name)
//openapi:header 200 Content-Type
//openapi:header 200 X-Typed Nope
//openapi:header 200 X-Wide Wide
//openapi:header 200 X-Listed []string
//openapi:header 200 X-Words int and more
//openapi:header 200 X-Twice
//openapi:header 200 x-twice int
//openapi:header 404 X-Gone
//openapi:header 200 X-Shown
//openapi:header 200 X-Plain string
//openapi:header 302 Location int
//openapi:header 200 X-Fine "Says something the code can't."
func Headed(r *web.Request) *web.Response {
	if r.Header.Get("X-Go") != "" {
		return web.Redirect("/api/things")
	}

	return web.JSON(Thing{}).WithHeader("X-Shown", "1").WithHeader("X-Plain", "1")
}

// Unheaded is on no route.
//
//openapi:header ok X-Status
//openapi:header 200
//openapi:header 200 X(Name)
//openapi:header 200 Content-Type
//openapi:header 200 X-Typed Nope
//openapi:header 200 X-Wide Wide
//openapi:header 200 X-Words int and more
//openapi:header 200 X-Twice
//openapi:header 200 X-Twice
//openapi:header 404 X-Gone
func Unheaded(r *web.Request) *web.Response {
	return web.NoContent()
}

// stamp isn't a handler.
//
//openapi:header 200 X-Stamp
func stamp() {}
