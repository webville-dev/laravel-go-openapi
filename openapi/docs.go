package openapi

import (
	"bytes"
	"cmp"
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

var versions = map[UI]string{Scalar: scalarVersion, SwaggerUI: swaggerUIVersion}

// showUI serves the page that renders the document.
func (p *Package) showUI(r *web.Request) *web.Response {
	settings := p.settings.Load()

	var page bytes.Buffer
	err := pages[settings.UI].Execute(&page, struct {
		Title, Version, SpecURL string
	}{
		Title:   cmp.Or(settings.Title, "API") + " documentation",
		Version: versions[settings.UI],
		SpecURL: settings.SpecPath,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.HTML(page.String())
}

// showSpec serves the document: the embedded one, or else the file that
// openapi:generate wrote.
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
		return web.Fail(err)
	}

	res := web.Text("")
	res.Body = document
	res.Header.Set("Content-Type", "application/json")

	return res
}
