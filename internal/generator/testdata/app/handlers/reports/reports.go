// Package reports exports the reports.
//
//openapi:tag Reports
package reports

import "go.laravel.com/web"

// Export downloads the reports.
func Export(*web.Request) *web.Response { return web.JSON([]string{}) }
