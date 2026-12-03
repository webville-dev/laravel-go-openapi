package openapi_test

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/vite"
	"go.laravel.com/web"

	openapi "github.com/webville-dev/laravel-go-openapi"
	"github.com/webville-dev/laravel-go-openapi/scalarui"
	"github.com/webville-dev/laravel-go-openapi/swaggerui"
)

// zip gzips text, as the UI's files are stored.
func zip(t *testing.T, text string) []byte {
	t.Helper()

	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	if _, err := zipped.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

// unzip reads what zip wrote.
func unzip(t *testing.T, content string) string {
	t.Helper()

	reader, err := gzip.NewReader(strings.NewReader(content))
	if err != nil {
		t.Fatalf("the body isn't gzip: %v", err)
	}
	text, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("the body isn't gzip: %v", err)
	}

	return string(text)
}

// attributes returns the value of the attribute in each tag of the page
// that has it, such as every src.
func attributes(page, name string) []string {
	var values []string
	for _, match := range regexp.MustCompile(` `+name+`="([^"]*)"`).FindAllStringSubmatch(page, -1) {
		values = append(values, match[1])
	}

	return values
}

func TestUIAssetsMustHoldWhatTheUILoads(t *testing.T) {
	cases := []struct {
		name   string
		ui     openapi.UI
		assets fs.FS
		want   []string
	}{
		{"nothing, for Scalar", openapi.Scalar, fstest.MapFS{},
			[]string{"openapi: Options.UIAssets has no standalone.js or standalone.js.gz", "set it to scalarui.Files", "leave it nil"}},
		{"Scalar's files, for Swagger UI", openapi.SwaggerUI, scalarui.Files,
			[]string{"openapi: Options.UIAssets has no swagger-ui-bundle.js or swagger-ui-bundle.js.gz", "set it to swaggerui.Files"}},
		{"Swagger UI's files, for Scalar", openapi.Scalar, swaggerui.Files,
			[]string{"has no standalone.js", "set it to scalarui.Files"}},
		{"Swagger UI's script without its stylesheet", openapi.SwaggerUI, fstest.MapFS{"swagger-ui-bundle.js": {}},
			[]string{"has no swagger-ui.css or swagger-ui.css.gz", "set it to swaggerui.Files"}},
		{"a directory named as the script", openapi.Scalar, fstest.MapFS{"standalone.js/part.js": {}},
			[]string{"has no standalone.js"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := laravel.New(laravel.Options{Packages: []laravel.Package{openapi.New(openapi.Options{UI: tc.ui, UIAssets: tc.assets})}})
			if err == nil {
				t.Fatal("the application started")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error doesn't say %q: %v", want, err)
				}
			}
		})
	}

	t.Run("files that aren't gzipped will do", func(t *testing.T) {
		assets := fstest.MapFS{"swagger-ui-bundle.js": {Data: []byte("bundle()")}, "swagger-ui.css.gz": {Data: zip(t, "body{}")}}
		client, _ := app(t, openapi.Options{UI: openapi.SwaggerUI, UIAssets: assets}, nil)
		client.Get("/docs/api").AssertOK()
	})
}

// With UIAssets the page loads everything from the application, and each
// URL it names is served. Without, the UI comes from jsDelivr at the
// version that the UI's package of this module holds, so the two can't
// drift apart.
func TestThePageLoadsTheUIFromTheApplicationOrTheCDN(t *testing.T) {
	cases := []struct {
		name    string
		options openapi.Options
		cdn     []string
		files   []string
	}{
		{"Scalar", openapi.Options{UIAssets: scalarui.Files},
			[]string{"https://cdn.jsdelivr.net/npm/@scalar/api-reference@" + scalarui.Version},
			[]string{"/docs/api/assets/standalone.js", "/docs/api/assets/init.js"}},
		{"Swagger UI", openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files},
			[]string{
				"https://cdn.jsdelivr.net/npm/swagger-ui-dist@" + swaggerui.Version + "/swagger-ui.css",
				"https://cdn.jsdelivr.net/npm/swagger-ui-dist@" + swaggerui.Version + "/swagger-ui-bundle.js",
			},
			[]string{"/docs/api/assets/swagger-ui.css", "/docs/api/assets/swagger-ui-bundle.js", "/docs/api/assets/init.js"}},
		{"Scalar, at the root", openapi.Options{Path: "/", UIAssets: scalarui.Files}, nil,
			[]string{"/assets/standalone.js", "/assets/init.js"}},
	}
	for _, tc := range cases {
		t.Run(tc.name+", from the application", func(t *testing.T) {
			client, _ := app(t, tc.options, nil)

			page := client.Get(cmp.Or(tc.options.Path, "/docs/api")).AssertOK()
			if strings.Contains(page.Body, "//") {
				t.Errorf("the page names another host:\n%s", page.Body)
			}
			urls := append(attributes(page.Body, "src"), attributes(page.Body, "href")...)
			if len(urls) != len(tc.files) {
				t.Fatalf("the page loads %v, want the files %v", urls, tc.files)
			}
			for i, url := range urls {
				file, version, _ := strings.Cut(url, "?v=")
				if !slices.Contains(tc.files, file) || version == "" {
					t.Errorf("the page loads %s, want one of %v with ?v= and the file's hash", url, tc.files)
				}
				// The URL is good for a year, so it has to be the hash's.
				res := client.WithHeader("Accept-Encoding", "gzip").Get(url).AssertOK().
					AssertHeader("Cache-Control", "public, max-age=31536000, immutable")
				body := res.Body
				if res.Header.Get("Content-Encoding") == "gzip" {
					body = unzip(t, body)
				}
				if len(body) < 500 {
					t.Errorf("%s is %d bytes, not a file of the UI's: %q", urls[i], len(body), body)
				}
			}
		})

		if tc.cdn == nil {
			continue
		}
		t.Run(tc.name+", from the CDN", func(t *testing.T) {
			tc.options.UIAssets = nil
			client, _ := app(t, tc.options, nil)

			page := client.Get("/docs/api").AssertOK()
			urls := append(attributes(page.Body, "href"), attributes(page.Body, "src")...)
			init := urls[len(urls)-1]
			if got := urls[:len(urls)-1]; !slices.Equal(got, tc.cdn) {
				t.Errorf("the page loads %v from the CDN, want %v", got, tc.cdn)
			}
			if !strings.HasPrefix(init, "/docs/api/assets/init.js?v=") {
				t.Errorf("the page's own script is %s, want the application's init.js", init)
			}
			client.Get(init).AssertOK().AssertHeader("Content-Type", "text/javascript; charset=utf-8")
			// Without UIAssets the route has the page's script and no more.
			client.Get("/docs/api/assets/standalone.js").AssertNotFound()
		})
	}
}

// A page under a Content-Security-Policy without 'unsafe-inline' can run no
// script written into it, so the pages have none: every script has a src.
// And with a nonce in the request's context, every tag that loads
// something carries it, and Scalar's page says it in the meta tag that
// Scalar reads.
func TestThePagesWorkUnderAStrictContentSecurityPolicy(t *testing.T) {
	loads := regexp.MustCompile(`<(script|link)\b[^>]*>`)
	inline := regexp.MustCompile(`(?s)<script\b[^>]*>\s*[^<\s]|<style\b|\sstyle=|\son[a-z]+=`)

	for _, tc := range []struct {
		name    string
		options openapi.Options
	}{
		{"Scalar from the CDN", openapi.Options{}},
		{"Scalar from the application", openapi.Options{UIAssets: scalarui.Files}},
		{"Swagger UI from the CDN", openapi.Options{UI: openapi.SwaggerUI}},
		{"Swagger UI from the application", openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := app(t, tc.options, nil)

			plain := client.Get("/docs/api").AssertOK().Body
			if found := inline.FindString(plain); found != "" {
				t.Errorf("the page has inline script or style, %q:\n%s", found, plain)
			}
			if strings.Contains(plain, "nonce") {
				t.Errorf("the page has a nonce that no request gave:\n%s", plain)
			}
			for _, tag := range loads.FindAllString(plain, -1) {
				if strings.HasPrefix(tag, "<script") && !strings.Contains(tag, ` src="`) {
					t.Errorf("the script %s has no src", tag)
				}
			}

			nonced := client.WithContext(func(ctx context.Context) context.Context {
				return vite.WithCSPNonce(ctx, `r4nd"om`)
			}).Get("/docs/api").AssertOK().Body
			tags := loads.FindAllString(nonced, -1)
			if len(tags) < 2 {
				t.Fatalf("the page loads %v", tags)
			}
			for _, tag := range tags {
				if !strings.Contains(tag, ` nonce="r4nd&#34;om"`) {
					t.Errorf("the tag %s doesn't carry the nonce", tag)
				}
			}
			meta := `<meta property="csp-nonce" content="r4nd&#34;om">`
			if scalar := tc.options.UI != openapi.SwaggerUI; strings.Contains(nonced, meta) != scalar {
				t.Errorf("the page has the nonce's meta tag: %t, want %t:\n%s", !scalar, scalar, nonced)
			}
		})
	}
}

// Swagger UI asks validator.swagger.io to check the document unless it is
// told not to, which sends the document's URL to another host.
func TestSwaggerUIsValidatorIsOff(t *testing.T) {
	client, _ := app(t, openapi.Options{UI: openapi.SwaggerUI}, nil)

	page := client.Get("/docs/api").AssertOK().Body
	sources := attributes(page, "src")
	script := client.Get(sources[len(sources)-1]).AssertOK().Body
	if !strings.Contains(script, "validatorUrl: null") {
		t.Errorf("the script that starts Swagger UI doesn't turn the validator off:\n%s", script)
	}
}

func TestAnAssetIsServedGzippedToAClientThatTakesGzip(t *testing.T) {
	const script = "console.log('the UI')"
	zipped := zip(t, script)
	assets := fstest.MapFS{
		"standalone.js.gz": {Data: zipped},
		"plain.css":        {Data: []byte("body{}")},
		"LICENSE":          {Data: []byte("MIT")},
		"NOTICES.txt":      {Data: []byte("notices")},
		"logo.bin":         {Data: []byte{0, 1}},
	}
	client, _ := app(t, openapi.Options{UIAssets: assets}, nil)

	t.Run("gzipped as stored", func(t *testing.T) {
		for _, accepts := range []string{"gzip", "br, GZIP;q=0.5", "deflate, *"} {
			res := client.WithHeader("Accept-Encoding", accepts).Get("/docs/api/assets/standalone.js").AssertOK().
				AssertHeader("Content-Encoding", "gzip").
				AssertHeader("Vary", "Accept-Encoding").
				AssertHeader("Content-Type", "text/javascript; charset=utf-8")
			if res.Body != string(zipped) {
				t.Errorf("Accept-Encoding: %s: the body isn't the stored file", accepts)
			}
		}
	})

	t.Run("unzipped for a client that doesn't", func(t *testing.T) {
		for _, accepts := range []string{"", "br", "gzip;q=0, identity", "gzip; q=0.0"} {
			res := client.WithHeader("Accept-Encoding", accepts).Get("/docs/api/assets/standalone.js").AssertOK().
				AssertHeaderMissing("Content-Encoding").
				AssertHeader("Vary", "Accept-Encoding").
				AssertHeader("Content-Type", "text/javascript; charset=utf-8")
			if res.Body != script {
				t.Errorf("Accept-Encoding: %s: the body is %q, want %q", accepts, res.Body, script)
			}
		}
	})

	t.Run("a file that isn't gzipped, as it is", func(t *testing.T) {
		res := client.WithHeader("Accept-Encoding", "gzip").Get("/docs/api/assets/plain.css").AssertOK().
			AssertHeaderMissing("Content-Encoding").
			AssertHeaderMissing("Vary").
			AssertHeader("Content-Type", "text/css; charset=utf-8")
		if res.Body != "body{}" {
			t.Errorf("the body is %q", res.Body)
		}
	})

	t.Run("with a type by its name", func(t *testing.T) {
		for file, want := range map[string]string{
			"LICENSE":     "text/plain; charset=utf-8",
			"NOTICES.txt": "text/plain; charset=utf-8",
			"logo.bin":    "application/octet-stream",
			"init.js":     "text/javascript; charset=utf-8",
		} {
			client.Get("/docs/api/assets/"+file).AssertOK().
				AssertHeader("Content-Type", want).
				AssertHeader("X-Content-Type-Options", "nosniff")
		}
	})
}

// The ETag is the file's, and each encoding has its own, so a cache never
// hands gzip to a client that asked for none. Only the URL with the file's
// hash is kept without asking again: any other URL may name new bytes
// tomorrow.
func TestAnAssetIsCachedByItsHash(t *testing.T) {
	assets := fstest.MapFS{"standalone.js.gz": {Data: zip(t, "console.log('the UI')")}}
	client, _ := app(t, openapi.Options{UIAssets: assets}, nil)
	zipping := client.WithHeader("Accept-Encoding", "gzip")

	page := client.Get("/docs/api").AssertOK().Body
	hashed := attributes(page, "src")[0]
	if !strings.HasPrefix(hashed, "/docs/api/assets/standalone.js?v=") {
		t.Fatalf("the page loads %s", hashed)
	}

	zipped := zipping.Get(hashed).AssertOK().AssertHeader("Cache-Control", "public, max-age=31536000, immutable")
	plain := client.Get(hashed).AssertOK().AssertHeader("Cache-Control", "public, max-age=31536000, immutable")
	etag, plainETag := zipped.Header.Get("ETag"), plain.Header.Get("ETag")
	if !strings.HasPrefix(etag, `"`) || !strings.HasPrefix(plainETag, `"`) || etag == plainETag {
		t.Fatalf("the ETags are %s gzipped and %s not, want two quoted tags that differ", etag, plainETag)
	}

	for _, url := range []string{"/docs/api/assets/standalone.js", "/docs/api/assets/standalone.js?v=0000000000000000"} {
		zipping.Get(url).AssertOK().AssertHeader("Cache-Control", "no-cache").AssertHeader("ETag", etag)
	}

	t.Run("a client that has the file is told so", func(t *testing.T) {
		for _, held := range []string{etag, "W/" + etag, `"other", ` + etag, "*"} {
			res := zipping.WithHeader("If-None-Match", held).Get(hashed)
			if res.Status != http.StatusNotModified || res.Body != "" {
				t.Errorf("If-None-Match: %s: the status is %d with %d bytes, want 304 and none", held, res.Status, len(res.Body))
			}
			res.AssertHeader("ETag", etag).
				AssertHeader("Cache-Control", "public, max-age=31536000, immutable").
				AssertHeader("Vary", "Accept-Encoding").
				AssertHeaderMissing("Content-Encoding")
		}
	})

	t.Run("a client that has another file, or the other encoding, is sent this one", func(t *testing.T) {
		for _, held := range []string{`"0000000000000000"`, plainETag} {
			zipping.WithHeader("If-None-Match", held).Get(hashed).AssertOK().AssertHeader("ETag", etag)
		}
	})
}

// The route serves the regular files in the root of UIAssets and nothing
// else, however the name is written.
func TestTheAssetsRouteServesNothingOutsideTheRoot(t *testing.T) {
	assets := fstest.MapFS{
		"standalone.js":     {Data: []byte("ui()")},
		"private/secret.js": {Data: []byte("secret")},
		"nested/standalone": {Data: []byte("nested")},
	}
	client, root := app(t, openapi.Options{UIAssets: assets}, nil)
	write(t, root+"/.env", "APP_KEY=secret")

	for _, path := range []string{
		"/docs/api/assets/missing.js",
		"/docs/api/assets/private",
		"/docs/api/assets/private/secret.js",
		"/docs/api/assets/private%2Fsecret.js",
		"/docs/api/assets/private%5Csecret.js",
		"/docs/api/assets/..%2F..%2F.env",
		"/docs/api/assets/..",
		"/docs/api/assets/%2E%2E",
		"/docs/api/assets/.",
		"/docs/api/assets/",
		"/docs/api/assets",
		"/docs/api/assets/standalone.js.gz",
	} {
		req, err := http.NewRequest(http.MethodGet, path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res := client.Do(req); res.Status != http.StatusNotFound {
			t.Errorf("GET %s is %d, want 404: %q", path, res.Status, res.Body)
		}
	}

	client.Get("/docs/api/assets/standalone.js").AssertOK()
}

// A file that is there and can't be read is the application's fault, not
// the visitor's: a 500 that is reported, and says nothing of why.
func TestAnAssetThatCantBeReadIsAServerError(t *testing.T) {
	assets := fstest.MapFS{"standalone.js": {Data: []byte("ui()")}, "extra.js.gz": {Data: []byte("not gzip")}}
	client, _ := app(t, openapi.Options{UIAssets: assets}, nil)

	client.WithHeader("Accept-Encoding", "gzip").Get("/docs/api/assets/extra.js").AssertOK()
	res := client.Get("/docs/api/assets/extra.js").AssertInternalServerError()
	if len(res.Reported) != 1 || !strings.HasPrefix(res.Reported[0].Error(), "openapi: reading the UI's extra.js: ") {
		t.Errorf("the application reported %v", res.Reported)
	}
}

func TestMiddlewareGuardsTheAssets(t *testing.T) {
	staffOnly := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if r.Header.Get("X-Staff") == "" {
			return web.Abort(http.StatusForbidden)
		}

		return next(r)
	})
	client, _ := app(t, openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files, Middleware: []web.Middleware{staffOnly}}, nil)

	for _, file := range []string{"swagger-ui-bundle.js", "swagger-ui.css", "init.js", "LICENSE"} {
		client.Get("/docs/api/assets/" + file).AssertForbidden()
		client.WithHeader("X-Staff", "1").Get("/docs/api/assets/" + file).AssertOK()
	}
}

// The licences that let the UIs be passed on ask to travel with them, so
// each package holds its UI's, and the route serves them beside the UI.
func TestTheUIPackagesCarryTheirLicences(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options openapi.Options
		files   map[string]string
	}{
		{"swaggerui", openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files}, map[string]string{
			"LICENSE":                          "Apache License",
			"NOTICE":                           "SmartBear",
			"swagger-ui-bundle.js.LICENSE.txt": "@license",
		}},
		{"scalarui", openapi.Options{UIAssets: scalarui.Files}, map[string]string{
			"LICENSE":             "MIT License",
			"THIRD_PARTY_NOTICES": "Apache License",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := app(t, tc.options, nil)
			for file, want := range tc.files {
				client.Get("/docs/api/assets/"+file).AssertOK().
					AssertHeader("Content-Type", "text/plain; charset=utf-8").
					AssertSee(want)
			}
		})
	}
}
