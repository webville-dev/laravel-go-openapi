// Package scalarui holds Scalar's API reference, so that an application
// can serve its documentation page without the browser reaching a CDN:
//
//	import (
//		openapi "github.com/webville-dev/laravel-go-openapi"
//		"github.com/webville-dev/laravel-go-openapi/scalarui"
//	)
//
//	openapi.New(openapi.Options{UIAssets: scalarui.Files})
//
// Importing the package adds about 1.4 MB to the binary: the standalone
// script of @scalar/api-reference at [Version], gzipped. An application
// that doesn't import it carries none of it.
//
// Scalar is under the MIT licence. Its LICENSE, and the notices of the
// libraries its script bundles, THIRD_PARTY_NOTICES, are in [Files] beside
// it, unchanged, and the documentation's routes serve them with it.
//
// The files are written by make ui/update in the openapi module, never by
// hand.
package scalarui

import (
	"embed"
	"io/fs"
)

//go:embed standalone.js.gz LICENSE THIRD_PARTY_NOTICES
var files embed.FS

// Files holds what the Scalar page loads, standalone.js.gz, and the licence
// files. It is for the UIAssets field of the openapi package's Options,
// with UI left as openapi.Scalar.
var Files fs.FS = files
