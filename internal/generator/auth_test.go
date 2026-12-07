package generator_test

import (
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// Can, Allows, and Allowed turn denials into false, nil and only return the
// policy's own errors, adding no 403 of their own.
func TestCanAllowsAndAllowedDropDenialsAndKeepPolicyErrors(t *testing.T) {
	cases := []struct {
		handler string
		want    []string
	}{
		{"CanDenyOnly", []string{"200"}},
		{"CanLookupOnly", []string{"200", "404"}},
		{"CanLookupAndDeny", []string{"200", "404"}},
		{"CanDenialLiteral", []string{"200"}},
		{"AllowsDenyOnly", []string{"200"}},
		{"AllowsLookup", []string{"200", "404"}},
		{"AllowedDenyOnly", []string{"200"}},
		{"AllowedLookup", []string{"200", "404"}},
		{"AllowedHeld", []string{"200", "404"}},
		{"GuestAllowedDenyOnly", []string{"200"}},
		{"GuestAllowedLookup", []string{"200", "404"}},
		{"AllowedConverted", []string{"200", "404"}},
		{"CanIgnoredError", []string{"200"}},
		{"CanWrappedDenial", []string{"200"}},
	}

	var routes []web.Route
	for _, tc := range cases {
		routes = append(routes, get("/api/can/"+tc.handler, "fixture/handlers/lookups."+tc.handler))
	}
	doc := documentOf(t, generator.Config{}, routes...)
	for _, tc := range cases {
		equal(t, tc.handler+"'s statuses", doc.statuses("/api/can/"+tc.handler, "get"), tc.want)
	}
	doc.wantWarnings()
}

// Denials are documented where their error reaches web.Fail, and not where
// the denial is written or discarded.
func TestDenialsAreDocumentedWhereTheirErrorReachesFail(t *testing.T) {
	cases := []struct {
		handler string
		want    []string
	}{
		{"AuthorizeDenialLiteral", []string{"204", "403", "451"}},
		{"AuthorizeAborted", []string{"204", "403"}},
		{"DirectDenyAsNotFound", []string{"204", "404"}},
		{"DirectDenyWithStatus", []string{"204", "410"}},
		{"DirectDeny", []string{"204", "403"}},
		{"DirectAllow", []string{"204", "403"}},
		{"DirectDenialLiteral", []string{"204", "451"}},
		{"AuthorizeZeroStatusDenial", []string{"204", "403"}},
		{"AuthorizeHandledNotFound", []string{"204", "403", "404", "410"}},
		{"AuthorizeHandledLookupOnly", []string{"204", "403"}},
		{"AuthorizeWrappedDenial", []string{"204", "403", "404", "451"}},
		{"DirectDenialHeader", []string{"204", "404"}},
	}

	var routes []web.Route
	for _, tc := range cases {
		routes = append(routes, get("/api/denials/"+tc.handler, "fixture/handlers/lookups."+tc.handler))
	}
	doc := documentOf(t, generator.Config{}, routes...)
	for _, tc := range cases {
		equal(t, tc.handler+"'s statuses", doc.statuses("/api/denials/"+tc.handler, "get"), tc.want)
	}
	equal(t, "DirectDenyAsNotFound's 404 body", doc.at("paths", "/api/denials/DirectDenyAsNotFound", "get", "responses", "404", "content", "application/json", "schema", "$ref"), "#/components/schemas/Error")
	equal(t, "DirectDenialHeader's 404 headers", doc.at("paths", "/api/denials/DirectDenialHeader", "get", "responses", "404", "headers"), map[string]any{"X-Hidden": text(true, "1")})
	doc.wantWarnings()
}

// A non-constant status in auth.DenyWithStatus still warns and adds no status.
func TestDynamicDenyWithStatusWarns(t *testing.T) {
	doc := documentOf(t, generator.Config{}, get("/api/denials/dynamic", "fixture/handlers/lookups.AuthorizeDynamicDeny"))

	equal(t, "AuthorizeDynamicDeny's statuses", doc.statuses("/api/denials/dynamic", "get"), []string{"204", "403"})
	doc.wantWarnings("handlers/lookups/can.go:62: GET /api/denials/dynamic: the status isn't a constant, so the error response it sends isn't documented")
}
