package openapi_test

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/web"

	openapi "github.com/webville-dev/laravel-go-openapi"
	"github.com/webville-dev/laravel-go-openapi/scalarui"
)

// List the package in the application's packages. The document then
// describes the API by the title and version given here, and the routes
// serve the file that openapi:generate wrote.
func ExampleNew() {
	laravel.Run(laravel.Options{
		Packages: []laravel.Package{
			openapi.New(openapi.Options{
				Title:       "Shop API",
				Version:     "2.1.0",
				Description: "Orders, and the products they hold.",
				Servers:     []string{"https://api.shop.example"},
				// An application embeds the directory in its binary
				// instead: see Options.Spec.
				Spec: os.DirFS("docs"),
			}),
		},
	})
}

// Serve the documentation where the browser can't reach a CDN: the
// application serves Scalar itself, from the scalarui package. For Swagger
// UI, set UI to openapi.SwaggerUI and UIAssets to swaggerui.Files.
func ExampleOptions_offline() {
	openapi.New(openapi.Options{
		UIAssets: scalarui.Files,
	})
}

// Without Options the API is titled "API", at version 1.0.0, and the
// document is read from docs/openapi.json on disk.
func ExampleNew_defaults() {
	laravel.Run(laravel.Options{
		Packages: []laravel.Package{openapi.New()},
	})
}

// Serve the documentation with Swagger UI at /reference, to staff alone.
// The routes run no middleware but the ones listed, so the first of
// them has to say who the reader is.
func ExampleOptions_serving() {
	// isStaff is the application's own check of who is asking.
	var isStaff func(r *web.Request) bool
	staffOnly := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if !isStaff(r) {
			return web.Abort(http.StatusForbidden)
		}

		return next(r)
	})

	openapi.New(openapi.Options{
		UI:         openapi.SwaggerUI,
		Path:       "/reference",
		SpecPath:   "/reference/openapi.json",
		Middleware: []web.Middleware{staffOnly},
	})
}

// Document the routes under /api/v2 alone, in place of every route of the
// API group.
func ExampleOptions_include() {
	openapi.New(openapi.Options{
		Version: "2.0.0",
		Include: func(route web.Route) bool {
			return route.JSON && strings.HasPrefix(route.URI, "/api/v2/")
		},
	})
}

// Put the groups that readers start with first, and describe a group that
// no one package's doc comment can speak for. The groups left out follow
// by name.
func ExampleOptions_tags() {
	openapi.New(openapi.Options{
		Tags: []openapi.Tag{
			{Name: "orders"},
			{Name: "products"},
			{Name: "account", Description: "The signed-in user's profile, addresses, and API tokens."},
		},
	})
}

// A Package has no routes to document until an application is built with
// it, so Generate returns an error.
func ExamplePackage_Generate_notInstalled() {
	_, _, err := openapi.New().Generate(".")
	fmt.Println(err)
	// Output:
	// openapi: the package isn't installed in a running application: list openapi.New() in laravel.Options.Packages
}

// Report is what the openapi:generate command prints from. A tool of the
// application's own can read the same numbers, such as to track how much
// of the API has a summary.
func ExamplePackage_Report() {
	docs := openapi.New(openapi.Options{Title: "Shop API"})
	app, err := laravel.New(laravel.Options{Packages: []laravel.Package{docs}})
	if err != nil {
		log.Fatal(err)
	}

	// The directory is the application's root, where its go.mod is.
	report, err := docs.Report(".")
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Close(); err != nil {
		log.Fatal(err)
	}

	for _, warning := range report.Warnings {
		fmt.Println(warning)
	}
	for _, handler := range report.Undocumented {
		fmt.Println("no summary:", handler)
	}
	fmt.Printf("%d of %d operations have a summary\n", report.Summarized, report.Operations)
}
