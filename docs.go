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
	"go.laravel.com/web"
)

// The UIs load from a CDN at an exact version, so a release of either
// can't change or break the page until the version here is raised.
const (
	scalarVersion    = "1.86.1"
	swaggerUIVersion = "5.36.0"
)

// pages are the HTML of each UI: a page that loads the UI's script and
// points it at the document's URL. Each is executed with Title, Version,
// and SpecURL. html/template escapes SpecURL as a JavaScript string, so a
// path of the application's choosing can't break out of the script.
var pages = map[UI]*template.Template{
	Scalar: template.Must(template.New("scalar").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
</head>
<body>
<div id="app"></div>
<script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@{{.Version}}"></script>
<script>
Scalar.createApiReference('#app', { url: {{.SpecURL}} })
</script>
</body>
</html>
`)),
	SwaggerUI: template.Must(template.New("swagger").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@{{.Version}}/swagger-ui.css">
</head>
<body>
<div id="swagger-ui"></div>
<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@{{.Version}}/swagger-ui-bundle.js"></script>
<script>
SwaggerUIBundle({ url: {{.SpecURL}}, dom_id: '#swagger-ui', deepLinking: true })
</script>
</body>
</html>
`)),
}

// versions are the versions of each UI's script that the pages load.
var versions = map[UI]string{Scalar: scalarVersion, SwaggerUI: swaggerUIVersion}

// showUI serves the page that renders the document. The page holds only
// the title and the document's URL: the browser fetches the document
// itself, so the page is served even before the document is generated.
func (p *Package) showUI(r *web.Request) *web.Response {
	settings := p.settings.Load()

	var page bytes.Buffer
	err := pages[settings.UI].Execute(&page, struct {
		Title, Version, SpecURL string
	}{
		Title:   settings.Title + " documentation",
		Version: versions[settings.UI],
		SpecURL: settings.SpecPath,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.HTML(page.String())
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
		return web.Fail(&unreadable{cause: err})
	}

	res := web.Text("")
	res.Body = document
	res.Header.Set("Content-Type", "application/json")

	return res
}

// unreadable is the error of a document that is there and can't be read,
// from the disk or from the application's [Options.Spec]. Laravel logs it
// and reports it with its cause's text, and the visitor is told "Server
// Error" and no more, unless the application is in debug mode.
//
// It doesn't unwrap to its cause. Laravel lets any error in the chain
// choose the response's status, headers, and body, and an error of the
// application's file system isn't one that was written to choose them for
// this route.
type unreadable struct {
	cause error
}

// Error returns the cause's message, after what was being done.
func (e *unreadable) Error() string { return "openapi: reading the document: " + e.cause.Error() }

// StatusCode makes the response a 500, whatever the cause says of itself.
func (e *unreadable) StatusCode() int { return http.StatusInternalServerError }

// Respond renders the error as JSON, where Laravel would send a client
// that didn't ask for JSON a page.
func (e *unreadable) Respond(r *web.Request) *web.Response {
	message := web.PublicMessage(r, e)

	return web.JSON(map[string]string{"message": message}).WithStatus(e.StatusCode())
}
