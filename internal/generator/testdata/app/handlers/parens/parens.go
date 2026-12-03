// Package parens calls a response's methods through parentheses, which
// gofmt leaves alone: the method is still selected, one node further down.
package parens

import (
	"io"
	"net/http"

	"go.laravel.com/web"
)

// rows writes the rows of a CSV file.
func rows(w io.Writer) error {
	_, err := io.WriteString(w, "a,b\n")

	return err
}

// Status sets the status through a parenthesized method.
func Status(r *web.Request) *web.Response {
	return (web.JSON(map[string]bool{"ok": true}).WithStatus)(http.StatusCreated)
}

// Header sets the media type through a parenthesized method.
func Header(r *web.Request) *web.Response {
	return (web.Stream(rows).WithHeader)("Content-Type", "text/csv")
}

// Chained sets the status on a response whose header was set through a
// parenthesized method.
func Chained(r *web.Request) *web.Response {
	return (web.Stream(rows).WithHeader)("Content-Type", "text/csv").WithStatus(http.StatusAccepted)
}
