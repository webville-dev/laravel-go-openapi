package openapi

import (
	"bytes"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"go.laravel.com/config"
	"go.laravel.com/vite"
	"go.laravel.com/web"
)

// The versions of the UIs that the pages load from the CDN. They are exact,
// so a release of either can't change or break the page until the version
// here is raised. make ui/update writes them, with the same versions of
// the files in the swaggerui and scalarui packages: never edit them by
// hand.
const (
	scalarVersion    = "1.86.1"
	swaggerUIVersion = "5.36.0"
)

// versions are the versions of each UI that the pages load from the CDN.
var versions = map[UI]string{Scalar: scalarVersion, SwaggerUI: swaggerUIVersion}

// A page is what a UI's HTML is executed with.
type page struct {
	// Title is the page's title.
	Title string
	// Document is the URL of the OpenAPI document.
	Document string
	// Script and Style are the URLs of the UI's script and stylesheet, on
	// the CDN or on the assets route. Style is empty for Scalar.
	Script, Style string
	// Init is the URL of the script that starts the UI, on the assets
	// route.
	Init string
	// Nonce is the request's Content-Security-Policy nonce, or empty.
	Nonce string
}

// pages are the HTML of each UI: a page that loads the UI's script, and
// then the script that starts it, which reads the document's URL from its
// own data-document attribute. There is no inline script or style, so the
// page works under a Content-Security-Policy that has no 'unsafe-inline',
// and html/template escapes every value as an attribute's.
//
// With a nonce, each tag carries it, and Scalar's page has it in a meta
// tag too, where Scalar reads it for the style element it adds.
var pages = map[UI]*template.Template{
	Scalar: template.Must(template.New("scalar").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
{{if .Nonce}}<meta property="csp-nonce" content="{{.Nonce}}">
{{end}}<title>{{.Title}}</title>
</head>
<body>
<div id="app"></div>
<script src="{{.Script}}"{{if .Nonce}} nonce="{{.Nonce}}"{{end}}></script>
<script src="{{.Init}}" data-ui="scalar" data-document="{{.Document}}"{{if .Nonce}} nonce="{{.Nonce}}"{{end}}></script>
</body>
</html>
`)),
	SwaggerUI: template.Must(template.New("swagger").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<link rel="stylesheet" href="{{.Style}}"{{if .Nonce}} nonce="{{.Nonce}}"{{end}}>
</head>
<body>
<div id="swagger-ui"></div>
<script src="{{.Script}}"{{if .Nonce}} nonce="{{.Nonce}}"{{end}}></script>
<script src="{{.Init}}" data-ui="swagger" data-document="{{.Document}}"{{if .Nonce}} nonce="{{.Nonce}}"{{end}}></script>
</body>
</html>
`)),
}

// showUI serves the page that renders the document. The page holds only
// the title and the URLs of the UI's files and of the document: the
// browser fetches the document itself, so the page is served even before
// the document is generated.
//
// When the request's context has a nonce, as [vite.WithCSPNonce] sets, the
// page's tags carry it.
func (p *Package) showUI(r *web.Request) *web.Response {
	settings := p.settings.Load()

	content := *p.page.Load()
	content.Nonce = vite.CSPNonce(r)

	var out bytes.Buffer
	if err := pages[settings.UI].Execute(&out, content); err != nil {
		return web.Fail(err)
	}

	return web.HTML(out.String())
}

// showSpec serves the document as application/json: the embedded one, or
// else the file that openapi:generate wrote, read from disk on each
// request. It answers 404, with a message that says to run the command,
// when neither is there, and 500 when the document can't be read. Both
// are JSON whatever the request accepts, as the document is.
func (p *Package) showSpec(r *web.Request) *web.Response {
	settings := p.settings.Load()

	var document []byte
	err := fs.ErrNotExist
	if settings.Spec != nil {
		document, err = fs.ReadFile(settings.Spec, filepath.Base(settings.Output))
	}
	if errors.Is(err, fs.ErrNotExist) {
		path := settings.Output
		if !filepath.IsAbs(path) {
			path = filepath.Join(config.From(r).App.BasePath, path)
		}
		document, err = os.ReadFile(path)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return web.JSON(map[string]string{
			"message": "The OpenAPI document hasn't been generated. Run the openapi:generate command.",
		}).WithStatus(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(&unreadable{what: "the document", cause: err})
	}

	res := web.Text("")
	res.Body = document
	res.Header.Set("Content-Type", "application/json")

	return res
}

// unreadable is the error of a document, or a file of the UI, that is there
// and can't be read, from the disk or from the application's
// [Options.Spec] or [Options.UIAssets]. Laravel logs it
// and reports it with its cause's text, and the visitor is told "Server
// Error" and no more, unless the application is in debug mode.
//
// It doesn't unwrap to its cause. Laravel lets any error in the chain
// choose the response's status, headers, and body, and an error of the
// application's file system isn't one that was written to choose them for
// these routes.
type unreadable struct {
	// what names the thing that was read, such as "the document".
	what  string
	cause error
}

// Error returns the cause's message, after what was being done.
func (e *unreadable) Error() string { return "openapi: reading " + e.what + ": " + e.cause.Error() }

// StatusCode makes the response a 500, whatever the cause says of itself.
func (e *unreadable) StatusCode() int { return http.StatusInternalServerError }

// Respond renders the error as JSON, where Laravel would send a client
// that didn't ask for JSON a page.
func (e *unreadable) Respond(r *web.Request) *web.Response {
	message := web.PublicMessage(r, e)

	return web.JSON(map[string]string{"message": message}).WithStatus(e.StatusCode())
}
