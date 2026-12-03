// Package numbers reads numbers out of paths with strconv.
package numbers

import (
	"net/http"
	"strconv"

	"go.laravel.com/web"
)

// Show reads each of its parameters as a number of some size.
func Show(r *web.Request) *web.Response {
	wide, err := strconv.ParseInt(r.PathValue("wide"), 10, 64)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	narrow, _ := strconv.ParseInt(r.PathValue("narrow"), 10, 32)
	tiny, _ := strconv.ParseInt(r.PathValue("tiny"), 10, 8)
	count, _ := strconv.ParseUint(r.PathValue("count"), 10, 16)

	// A variable that holds the text is the parameter still.
	text := r.PathValue("plain")
	plain, _ := strconv.Atoi(text)

	// Base 16 takes letters, and base 0 a prefix such as 0x: neither is
	// what a schema calls an integer.
	hex, _ := strconv.ParseInt(r.PathValue("hex"), 16, 64)
	loose, _ := strconv.ParseInt(r.PathValue("loose"), 0, 64)

	return web.JSON([]int64{wide, narrow, tiny, int64(count), int64(plain), hex, loose})
}
