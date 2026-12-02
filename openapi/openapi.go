// Package openapi documents a Laravel application's API as OpenAPI 3.1,
// reading the routes, handlers, forms, and rules the application already
// has. Install it by listing it in the application's packages:
//
//	laravel.Options{
//		Packages: []laravel.Package{openapi.New(openapi.Options{Spec: docs.Files})},
//	}
//
// The package adds the openapi:generate command, which writes the document
// to docs/openapi.json, and two routes: /docs/api, which shows the document
// in Scalar or Swagger UI, and /docs/openapi.json, which serves it.
package openapi

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync/atomic"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/example/laravel-openapi/internal/generator"
	"github.com/example/laravel-openapi/internal/spec"
)

// UI is the page that shows the document at [Options.Path].
type UI string

const (
	// Scalar shows the document with Scalar's API reference.
	Scalar UI = "scalar"
	// SwaggerUI shows the document with Swagger UI.
	SwaggerUI UI = "swagger"
)

// Options configures the package. The zero Options documents the API
// group's routes, writes docs/openapi.json, and serves it with Scalar at
// /docs/api.
type Options struct {
	// Title names the API, "API" unless set.
	Title string
	// Version is the API's version, "1.0.0" unless set.
	Version string
	// Description introduces the API. It may hold Markdown.
	Description string
	// Servers are the base URLs the API answers at, such as
	// https://api.example.com. Without any, clients call the host that
	// served the document.
	Servers []string

	// Output is where openapi:generate writes the document, relative to the
	// application's root. It defaults to docs/openapi.json.
	Output string
	// Spec holds the generated document, embedded in the binary so the
	// routes serve it wherever the application is deployed:
	//
	//	//go:embed *
	//	var Files embed.FS
	//
	// The document is read from the file named as Output's last element,
	// such as openapi.json. Without Spec, or until the file is generated,
	// the routes read Output from disk.
	Spec fs.FS

	// UI chooses the page at Path: [Scalar], the default, or [SwaggerUI].
	// The OPENAPI_UI variable overrides it.
	UI UI
	// Path is where the UI is served, /docs/api unless set. The
	// OPENAPI_DOCS_PATH variable overrides it.
	Path string
	// SpecPath is where the document is served, /docs/openapi.json unless
	// set. The OPENAPI_SPEC_PATH variable overrides it.
	SpecPath string
	// Middleware runs before the two routes, such as to let only signed-in
	// staff read the documentation.
	Middleware []web.Middleware
	// Disabled leaves the two routes out, keeping the command. Setting the
	// OPENAPI_DOCS variable to false does the same, such as in production.
	Disabled bool

	// Include reports whether a route is documented. Nil documents the
	// routes of the API group that the application's own functions handle.
	Include func(route web.Route) bool
	// ExactLengths writes a string's Min and Max as minLength and
	// maxLength. Set it when the application removed the TrimStrings
	// middleware: by default a limit is written so that it measures the
	// trimmed text, as Laravel does.
	ExactLengths bool
	// SessionCookie names the session cookie in the security scheme of
	// routes behind auth.Authenticate, laravel_session unless set.
	SessionCookie string
}

// Package is the installed package. Each application needs a Package of
// its own, as calling [New] in bootstrap.Options gives it.
type Package struct {
	options Options
	// settings are the options with the environment applied.
	settings atomic.Pointer[Options]
	// router shares the application's route table, which the command reads
	// once every route is registered.
	router atomic.Pointer[routing.Router]
}

// New returns the package, for [laravel.Options.Packages].
func New(options ...Options) *Package {
	p := &Package{}
	if len(options) > 0 {
		p.options = options[0]
	}

	return p
}

// Register adds the command and the documentation's routes.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	settings := p.options
	settings.Output = cmp.Or(settings.Output, "docs/openapi.json")
	settings.UI = UI(strings.ToLower(env.String("OPENAPI_UI", string(cmp.Or(settings.UI, Scalar)))))
	settings.Path = cleanPath(env.String("OPENAPI_DOCS_PATH", cmp.Or(settings.Path, "/docs/api")))
	settings.SpecPath = cleanPath(env.String("OPENAPI_SPEC_PATH", cmp.Or(settings.SpecPath, "/docs/openapi.json")))
	settings.Disabled = !env.Bool("OPENAPI_DOCS", !settings.Disabled)

	switch settings.UI {
	case Scalar, SwaggerUI:
	case "swagger-ui", "swaggerui":
		settings.UI = SwaggerUI
	default:
		return fmt.Errorf("the documentation's UI is %q: set OPENAPI_UI or Options.UI to %q or %q", settings.UI, Scalar, SwaggerUI)
	}
	if settings.Path == settings.SpecPath {
		return fmt.Errorf("the UI and the document are both served at %s: give Options.Path and Options.SpecPath different paths", settings.Path)
	}
	p.settings.Store(&settings)

	// A bare route's router shares the table that every route is added to,
	// the application's own included, so the command can list them all.
	app.Bare(func(route *routing.Router, _ *config.Config) {
		p.router.Store(route)
		if settings.Disabled {
			return
		}
		docs := route.Middleware(settings.Middleware...)
		docs.Get(settings.Path, p.showUI).Name("openapi.ui")
		docs.Get(settings.SpecPath, p.showSpec).Name("openapi.spec")
	})
	app.Commands(&generate{pkg: p})

	return nil
}

func cleanPath(path string) string {
	return "/" + strings.Trim(path, "/")
}

// Routes returns the application's routes, as [laravel.App.Routes] does.
// It returns nil before the application is built.
func (p *Package) Routes() []web.Route {
	router := p.router.Load()
	if router == nil {
		return nil
	}

	return router.Routes()
}

// Generate reads the application's source in dir and returns the document
// as JSON, with a warning for each thing the document leaves out because
// it couldn't be read.
//
// The document depends only on the source and the Options, never on the
// environment, so the same commit gives the same bytes on a laptop and in
// CI.
func (p *Package) Generate(dir string) (document []byte, warnings []string, err error) {
	settings := p.settings.Load()
	if settings == nil || p.router.Load() == nil {
		return nil, nil, errors.New("openapi: the package isn't installed in a running application: list openapi.New() in laravel.Options.Packages")
	}

	result, err := generator.Generate(generator.Config{
		Dir:           dir,
		Title:         settings.Title,
		Version:       settings.Version,
		Description:   settings.Description,
		Servers:       settings.Servers,
		Include:       settings.Include,
		ExactLengths:  settings.ExactLengths,
		SessionCookie: settings.SessionCookie,
	}, p.Routes())
	if err != nil {
		return nil, nil, err
	}

	for _, warning := range result.Warnings {
		warnings = append(warnings, warning.String())
	}
	document, err = spec.Marshal(result.Document)

	return document, warnings, err
}
