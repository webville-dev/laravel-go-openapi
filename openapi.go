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

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
	"github.com/webville-dev/laravel-go-openapi/internal/spec"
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
	// RequireSummaries makes each handler without a summary a warning, so
	// that --strict fails until every handler has a doc comment or a
	// //openapi:summary. The generator never writes a summary of its own.
	RequireSummaries bool
	// Tags orders the groups of operations in the UI: those named come
	// first, in this order, and the rest follow by name. A Description
	// replaces the one from the packages' doc comments, such as for a group
	// that several packages share.
	Tags []Tag
}

// A Tag names a group of operations, as a package or //openapi:tag does,
// and describes it. The Description may hold Markdown.
type Tag struct {
	Name        string
	Description string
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
	report, err := p.Report(dir)
	if err != nil {
		return nil, nil, err
	}

	return report.Document, report.Warnings, nil
}

// Report is a generated document with what it leaves out and how much of
// the API has a summary.
type Report struct {
	// Document is the document as JSON.
	Document []byte
	// Warnings are the things the document leaves out because they
	// couldn't be read, and the problems with //openapi: directives.
	Warnings []string
	// Operations is how many operations the document has, and Summarized
	// how many of them have a summary.
	Operations, Summarized int
	// Undocumented lists the handlers without a summary, each with its
	// position and the operations it handles.
	Undocumented []string

	// notes are the choices the generator made that the author may want to
	// make themselves, such as the name of a component whose own name was
	// taken. The command prints them, and --strict lets them pass.
	notes []string
}

// Report reads the application's source in dir, as [Package.Generate]
// does, and also reports which handlers have no summary.
func (p *Package) Report(dir string) (*Report, error) {
	settings := p.settings.Load()
	if settings == nil || p.router.Load() == nil {
		return nil, errors.New("openapi: the package isn't installed in a running application: list openapi.New() in laravel.Options.Packages")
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

		RequireSummaries: settings.RequireSummaries,
		Tags:             tags(settings.Tags),
	}, p.Routes())
	if err != nil {
		return nil, err
	}

	report := &Report{Operations: result.Coverage.Operations, Summarized: result.Coverage.Summarized}
	for _, warning := range result.Warnings {
		if warning.Advisory {
			report.notes = append(report.notes, warning.String())
			continue
		}
		report.Warnings = append(report.Warnings, warning.String())
	}
	for _, handler := range result.Coverage.Undocumented {
		report.Undocumented = append(report.Undocumented, handler.String())
	}
	report.Document, err = spec.Marshal(result.Document)

	return report, err
}

func tags(list []Tag) []generator.Tag {
	out := make([]generator.Tag, len(list))
	for i, tag := range list {
		out[i] = generator.Tag(tag)
	}

	return out
}
