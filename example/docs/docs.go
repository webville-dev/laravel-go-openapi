// Package docs holds the API's OpenAPI document, which the openapi:generate
// command writes to openapi.json.
package docs

import "embed"

// Files embeds everything here, so the application compiles before the
// document is first generated.
//
//go:embed *
var Files embed.FS
