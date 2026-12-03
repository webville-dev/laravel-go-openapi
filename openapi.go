// Package openapi documents a Laravel application's API as OpenAPI 3.1,
// reading the routes, handlers, forms, and rules the application already
// has. There is no second description of the API to keep in step with the
// code: where the code can't say something, an //openapi: directive in a
// doc comment does.
//
// # Install
//
// List the package in the application's packages:
//
//	import openapi "github.com/webville-dev/laravel-go-openapi"
//
//	laravel.Options{
//		Packages: []laravel.Package{openapi.New(openapi.Options{Spec: docs.Files})},
//	}
//
// [New] takes the [Options], and the zero Options work. docs.Files is the
// directory the document is written to, embedded in the binary: see
// [Options.Spec].
//
// # Generate
//
// The package adds the openapi:generate command, which reads the
// application's source and writes the document to docs/openapi.json:
//
//	go run . openapi:generate                    # write the document
//	go run . openapi:generate --check --strict   # CI: fail if it is stale or incomplete
//
// The command needs the Go toolchain and the application's source, so it
// runs in development and CI, not from a deployed binary. The document
// depends only on the source and the Options, so it is committed, and
// --check compares the committed file with the source.
//
// [Package.Generate] returns what the command writes, for a test or a tool
// of the application's own. [Package.Report] returns a [Report], which
// also says how many operations have a summary and which handlers have
// none.
//
// # Serve
//
// The package adds three routes: GET /docs/api, which shows the document
// in Scalar or Swagger UI, as [Options.UI] chooses with a [UI], GET
// /docs/openapi.json, which serves the document itself, and GET
// /docs/api/assets/{file}, which serves the page's script. None reads the
// source: they serve the file the command wrote. [Options.Middleware]
// guards the routes and [Options.Disabled] leaves them out.
//
// The page loads the UI from jsDelivr unless [Options.UIAssets] holds it,
// as the swaggerui and scalarui packages of this module do: then the
// application serves the UI itself, and the browser reaches nothing else.
//
// The UI groups the operations by the package that handles them.
// [Options.Tags] orders and describes the groups, each with a [Tag].
//
// The README lists what is read from the code, the //openapi: directives,
// and the warnings that --strict fails on.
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

// UI is the page that shows the document at [Options.Path]. Its values are
// [Scalar] and [SwaggerUI]. The zero UI is Scalar, and any other value
// stops the application starting.
//
// Either page is a few lines of HTML that load the UI's script from
// jsDelivr at an exact version, so the browser needs to reach the CDN, and
// a release of the UI can't change the page until the package's version of
// it is raised. [Options.UIAssets] has the application serve the script
// instead.
//
// The page has no inline script or style, and puts the request's nonce on
// its tags when the context has one, as Laravel's vite.WithCSPNonce sets
// it, so it
// works under a Content-Security-Policy without 'unsafe-inline' for
// scripts. Scalar adds styles of its own that need 'unsafe-inline' in
// style-src; Swagger UI needs nothing. Swagger UI's validator is off, so
// the document's URL isn't sent to validator.swagger.io.
type UI string

const (
	// Scalar shows the document with Scalar's API reference,
	// @scalar/api-reference. It is the default.
	Scalar UI = "scalar"
	// SwaggerUI shows the document with Swagger UI, swagger-ui-dist.
	SwaggerUI UI = "swagger"
)

// Options configures the package. The zero Options documents the API
// group's routes, writes docs/openapi.json, and serves it with Scalar at
// /docs/api.
//
// Title, Version, Description, Servers, Include, ExactLengths,
// SessionCookie, RequireSummaries, and Tags decide what the document says.
// The rest decide where it is written and how it is served, and change
// none of its bytes.
type Options struct {
	// Title names the API, as the document's info.title. It defaults to
	// "API". The UI's page is titled with it too.
	Title string
	// Version is the API's own version, as the document's info.version,
	// and not the version of OpenAPI. It defaults to "1.0.0".
	Version string
	// Description introduces the API, as the document's info.description.
	// It may hold Markdown. Empty leaves it out.
	Description string
	// Servers are the base URLs the API answers at, such as
	// https://api.example.com, in the order the UI offers them. Without
	// any, clients call the host that served the document.
	Servers []string

	// Output is the file that openapi:generate writes, and that its --check
	// compares. It defaults to docs/openapi.json. A relative path is
	// relative to the application's root, the base path in its
	// configuration. The command's --output flag replaces it for one run.
	// The command needs to write to the file's directory, and not only to
	// the file: it replaces the file in one step, by renaming a new one
	// over it, so that a request never reads half a document.
	Output string
	// Spec holds the generated document, embedded in the binary so the
	// routes serve it wherever the application is deployed:
	//
	//	//go:embed *
	//	var Files embed.FS
	//
	// The document is read from the file in Spec's root named as Output's
	// last element, such as openapi.json, so Spec is the directory that
	// Output is in. An embedded document is the one the binary was built
	// with: generating again changes what is served only once the
	// application is rebuilt.
	//
	// Nil, or a Spec that doesn't have the file yet, has the route read
	// Output from disk on each request instead. With neither, the route
	// answers 404 with a message to run openapi:generate.
	Spec fs.FS

	// UI chooses the page at Path: [Scalar], the default, or [SwaggerUI].
	// Any other value is an error from [Package.Register], which stops the
	// application starting.
	UI UI
	// UIAssets holds the UI's files, for the application to serve them
	// itself, so that the page works offline and the browser reaches
	// nothing but the application. Nil, the default, has the page load the
	// UI from jsDelivr. Set it to the Files of this module's package for
	// the UI chosen:
	//
	//	openapi.Options{UIAssets: scalarui.Files}
	//	openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files}
	//
	// The files are served at Path's assets, such as
	// /docs/api/assets/standalone.js, behind Middleware. Scalar's page loads
	// standalone.js, and Swagger UI's swagger-ui-bundle.js and
	// swagger-ui.css, each from the root of UIAssets, stored either under
	// that name or gzipped with .gz added. Every other regular file in the
	// root is served too, such as the UI's licence, and nothing below it.
	// A UIAssets without a file the chosen UI loads, such as scalarui.Files
	// with [SwaggerUI], is an error from [Package.Register].
	UIAssets fs.FS
	// Path is where the UI is served. It defaults to /docs/api. A leading
	// slash is added and trailing ones are removed, so "reference" is
	// /reference.
	Path string
	// SpecPath is where the document is served, and where the UI loads it
	// from. It defaults to /docs/openapi.json and is cleaned as Path is.
	// The two must differ: the same path for both is an error from
	// [Package.Register].
	SpecPath string
	// Middleware runs before the routes, the UI's files included, in order,
	// such as to let only signed-in staff read the documentation. The routes are outside the
	// web and API groups, so without any they run no middleware at all:
	// no session, and no authentication.
	Middleware []web.Middleware
	// Disabled leaves the routes out and keeps the command. The
	// OPENAPI_DOCS variable of the application's environment, when set,
	// decides instead: false leaves the routes out, such as in production,
	// and true adds them whatever Disabled says.
	Disabled bool

	// Include reports whether a route is documented. Nil documents the
	// routes of the API group that the application's own functions handle,
	// which leaves out the web group's routes, Laravel's own, the ones of
	// this package, and a route with a wildcard such as {path...}, which
	// OpenAPI's paths can't say.
	Include func(route web.Route) bool
	// ExactLengths writes a string's Min and Max as minLength and
	// maxLength. Set it when the application removed the TrimStrings
	// middleware. It is false by default, when a limit is written as a
	// pattern that measures the trimmed text, as Laravel does: minLength
	// would count the spaces that the application trims before it counts.
	ExactLengths bool
	// SessionCookie names the session cookie in the security scheme of
	// routes behind auth.Authenticate. It defaults to laravel_session. Set
	// it when the application's configuration renames the cookie: the
	// generator doesn't read the configuration.
	SessionCookie string
	// RequireSummaries makes each handler without a summary a warning, so
	// that --strict fails until every handler has a doc comment or a
	// //openapi:summary. It is false by default, when a missing summary is
	// only counted, in [Report.Summarized]. The generator never writes a
	// summary of its own.
	RequireSummaries bool
	// Tags orders the groups of operations in the UI: those named come
	// first, in this order, and the rest follow by name. A Description
	// replaces the one from the packages' doc comments, such as for a group
	// that several packages share. Nil orders every group by name. A Tag
	// that names a group no operation is in, or one already listed, is
	// left out with a warning.
	Tags []Tag
}

// A Tag names a group of operations and describes it. An operation's group
// is the package that handles it, or what an //openapi:tag directive on the
// package or the handler names instead. A Tag in [Options.Tags] places the
// group among the others in the UI and may describe it.
type Tag struct {
	// Name is the group's name, as the operations' tags spell it, such as
	// "posts". Names are matched exactly.
	Name string
	// Description introduces the group in the UI. It may hold Markdown.
	// Empty keeps the description from the doc comment of the package that
	// handles the group, if it has one.
	Description string
}

// Package is the package as one application has it installed: it
// implements [laravel.Package], and holds the application's route table
// for [Package.Generate] and [Package.Report] to read.
//
// Each application needs a Package of its own, as calling [New] in
// bootstrap.Options gives it. A Package is of no use until an application
// is built with it: [Package.Routes] returns nil and Generate and Report
// return an error. Routes, Generate, and Report may be called from several
// goroutines.
type Package struct {
	options Options
	// settings are the options with the environment applied.
	settings atomic.Pointer[Options]
	// page is what the UI's page is executed with, but for the request's
	// nonce.
	page atomic.Pointer[page]
	// router shares the application's route table, which the command reads
	// once every route is registered.
	router atomic.Pointer[routing.Router]
}

// New returns the package, for [laravel.Options.Packages]. It takes one
// Options, or none for the zero Options; any after the first are ignored.
//
// New checks nothing. The Options are checked when the application is
// built, where [Package.Register] reports an unknown [Options.UI], an
// [Options.Path] equal to [Options.SpecPath], or an [Options.UIAssets]
// without the UI's files.
func New(options ...Options) *Package {
	p := &Package{}
	if len(options) > 0 {
		p.options = options[0]
	}

	return p
}

// withDefaults returns the options with each empty setting replaced by the
// default that its field's comment states. It is the one place the
// defaults are set: the routes, the command, and the generator all read
// the options it returns, which Register stores.
func (o Options) withDefaults() Options {
	o.Title = cmp.Or(o.Title, "API")
	o.Version = cmp.Or(o.Version, "1.0.0")
	o.Output = cmp.Or(o.Output, "docs/openapi.json")
	o.UI = cmp.Or(o.UI, Scalar)
	o.Path = cleanPath(cmp.Or(o.Path, "/docs/api"))
	o.SpecPath = cleanPath(cmp.Or(o.SpecPath, "/docs/openapi.json"))
	o.SessionCookie = cmp.Or(o.SessionCookie, "laravel_session")

	return o
}

// Register adds the openapi:generate command and, unless they are disabled,
// the three routes, named openapi.ui, openapi.spec, and openapi.assets.
// Laravel calls it while it builds the application; an application doesn't.
//
// It applies the defaults to the Options, as withDefaults does, and reads
// OPENAPI_DOCS from the application's environment. It returns an error, which stops the
// application starting, when [Options.UI] is neither [Scalar] nor
// [SwaggerUI], when [Options.Path] and [Options.SpecPath] are the same
// path, or when [Options.UIAssets] is set and lacks a file that the UI's
// page loads.
func (p *Package) Register(app *laravel.Registrar) error {
	settings := p.options.withDefaults()
	settings.Disabled = !app.Env().Bool("OPENAPI_DOCS", !settings.Disabled)

	if settings.UI != Scalar && settings.UI != SwaggerUI {
		return fmt.Errorf("the documentation's UI is %q: set Options.UI to openapi.Scalar or openapi.SwaggerUI", settings.UI)
	}
	if settings.Path == settings.SpecPath {
		return fmt.Errorf("the UI and the document are both served at %s: give Options.Path and Options.SpecPath different paths", settings.Path)
	}
	script, style, init, err := settings.links()
	if err != nil {
		return err
	}
	p.settings.Store(&settings)
	p.page.Store(&page{
		Title:    settings.Title + " documentation",
		Document: settings.SpecPath,
		Script:   script,
		Style:    style,
		Init:     init,
	})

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
		docs.Get(settings.assetsPath()+"/{file}", p.showAsset).Name("openapi.assets")
	})
	app.Commands(&generate{pkg: p})

	return nil
}

// cleanPath returns path with one leading slash and no trailing one, so
// "docs/", "/docs", and "docs" are all "/docs", and "" is "/".
func cleanPath(path string) string {
	return "/" + strings.Trim(path, "/")
}

// Routes returns every route of the application, as [laravel.App.Routes]
// does: the ones of this package among them, and not only the ones that
// [Options.Include] documents. It returns nil before the application is
// built.
func (p *Package) Routes() []web.Route {
	router := p.router.Load()
	if router == nil {
		return nil
	}

	return router.Routes()
}

// Generate reads the application's source in dir, its root, where its
// go.mod is, and returns the document as indented JSON that ends with a
// line break: the bytes that openapi:generate writes. Each warning is one
// thing the document leaves out because it couldn't be read from the
// source, or one //openapi: directive that is wrong, in the form of
// [Report.Warnings]. The command's --strict fails when there are any;
// Generate doesn't, and returns the document with them.
//
// The document depends only on the source and the Options, never on the
// environment, so the same commit gives the same bytes on a laptop and in
// CI.
//
// Generate loads and type-checks the application's packages, which takes
// about a second and needs the Go toolchain on the PATH. It returns an
// error when no application has been built with the Package, or when the
// source in dir can't be loaded. Source that doesn't compile is an error
// too, rather than a document of the part that does. So is a panic in the
// generator itself, which is a bug in this package: the error names the
// route that was being read and ends with the stack, to report. A panic
// in [Options.Include] is the application's own, and isn't caught.
func (p *Package) Generate(dir string) (document []byte, warnings []string, err error) {
	report, err := p.Report(dir)
	if err != nil {
		return nil, nil, err
	}

	return report.Document, report.Warnings, nil
}

// errNotInstalled is the error of a Package that no application was built
// with, from the command, [Package.Generate], and [Package.Report] alike.
var errNotInstalled = errors.New("openapi: the package isn't installed in a running application: list openapi.New() in laravel.Options.Packages")

// Report is a generated document with what it leaves out and how much of
// the API has a summary. [Package.Report] returns one; it is what
// openapi:generate prints from.
type Report struct {
	// Document is the document as indented JSON that ends with a line
	// break, as [Package.Generate] returns it.
	Document []byte
	// Warnings are the things the document leaves out because they
	// couldn't be read, and the problems with //openapi: directives. A
	// route's warning is "file:line: METHOD /path: message" and a
	// directive's is "file:line: message", with the file relative to the
	// application's root, and "-" for a warning that has no place in the
	// source. The routes' warnings come first, in the order of the route
	// table, and the directives' follow in the order of the source. It is
	// nil when the document says all that the code does.
	Warnings []string
	// Operations is how many operations the document has, one for each
	// method of each documented route, and Summarized how many of them
	// have a summary. A summary is the first sentence of the handler's doc
	// comment, or its //openapi:summary.
	Operations, Summarized int
	// Undocumented lists the handlers without a summary, each once, as
	// "file:line: package.Handler (METHOD /path, ...)" with every
	// operation it handles, since one doc comment summarizes them all. It
	// is nil when Summarized equals Operations.
	Undocumented []string

	// notes are the choices the generator made that the author may want to
	// make themselves, such as the name of a component whose own name was
	// taken. The command prints them, and --strict lets them pass.
	notes []string
}

// Report reads the application's source in dir, as [Package.Generate]
// does and at the same cost, and also reports how many operations have a
// summary and which handlers have none. It returns an error where Generate
// does, and when the document can't be encoded as JSON. The Report is nil
// with an error, never a part of one, and never nil without.
func (p *Package) Report(dir string) (*Report, error) {
	settings := p.settings.Load()
	if settings == nil || p.router.Load() == nil {
		return nil, errNotInstalled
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
	if err != nil {
		return nil, fmt.Errorf("openapi: encoding the document: %w", err)
	}

	return report, nil
}

// tags converts the Options' tags to the generator's, which can't import
// this package's type.
func tags(list []Tag) []generator.Tag {
	out := make([]generator.Tag, len(list))
	for i, tag := range list {
		out[i] = generator.Tag(tag)
	}

	return out
}
