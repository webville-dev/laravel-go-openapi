// Package swaggerui holds Swagger UI, so that an application can serve its
// documentation page without the browser reaching a CDN:
//
//	import (
//		openapi "github.com/webville-dev/laravel-go-openapi"
//		"github.com/webville-dev/laravel-go-openapi/swaggerui"
//	)
//
//	openapi.New(openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files})
//
// Importing the package adds about 0.5 MB to the binary: the script and the
// stylesheet of swagger-ui-dist at [Version], gzipped. An application that
// doesn't import it carries none of it.
//
// Swagger UI is SmartBear Software's, under the Apache License 2.0. Its
// LICENSE and NOTICE, and the notices of the libraries its script bundles,
// swagger-ui-bundle.js.LICENSE.txt, are in [Files] beside it, unchanged, and
// the documentation's routes serve them with it.
//
// The files are written by make ui/update in the openapi module, never by
// hand.
package swaggerui

import (
	"embed"
	"io/fs"
)

//go:embed swagger-ui-bundle.js.gz swagger-ui.css.gz LICENSE NOTICE swagger-ui-bundle.js.LICENSE.txt
var files embed.FS

// Files holds what the Swagger UI page loads, swagger-ui-bundle.js.gz and
// swagger-ui.css.gz, and the licence files. It is for the UIAssets field of
// the openapi package's Options, with UI set to openapi.SwaggerUI.
var Files fs.FS = files
