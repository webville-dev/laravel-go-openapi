package openapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	openapi "github.com/webville-dev/laravel-go-openapi"
)

const (
	scalarScript  = `<script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.86.1"></script>`
	swaggerScript = `<script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/swagger-ui-bundle.js"></script>`
)

// app boots an application that has the package installed, rooted in an
// empty directory.
func app(t *testing.T, options openapi.Options, env map[string]string) (*laraveltest.Client, string) {
	t.Helper()

	root := t.TempDir()
	// The application has no database, whatever the shell running the
	// tests has set.
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	env["DATABASE_URL"] = ""

	return laraveltest.New(t, laravel.Options{
		Packages:  []laravel.Package{openapi.New(options)},
		Configure: func(cfg *config.Config, _ *config.Env) { cfg.App.BasePath = root },
	}, laraveltest.Env(env)), root
}

func TestTheOptionChoosesTheUI(t *testing.T) {
	cases := []struct {
		name   string
		option openapi.UI
		want   string
		not    string
	}{
		{"Scalar unless told otherwise", "", scalarScript, "swagger-ui"},
		{"the Scalar option", openapi.Scalar, scalarScript, "swagger-ui"},
		{"the Swagger UI option", openapi.SwaggerUI, swaggerScript, "scalar"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := app(t, openapi.Options{Title: "Shop", UI: tc.option}, nil)

			page := client.Get("/docs/api").AssertOK()
			for _, want := range []string{tc.want, `data-document="/docs/openapi.json"`, "<title>Shop documentation</title>"} {
				if !strings.Contains(page.Body, want) {
					t.Errorf("the page doesn't contain %s:\n%s", want, page.Body)
				}
			}
			if strings.Contains(page.Body, tc.not) {
				t.Errorf("the page loads the other UI too:\n%s", page.Body)
			}
			if strings.Contains(page.Body, "latest") {
				t.Errorf("the page loads a UI without an exact version:\n%s", page.Body)
			}
		})
	}
}

func TestAnUnknownUIStopsTheApplicationStarting(t *testing.T) {
	_, err := laravel.New(laravel.Options{Packages: []laravel.Package{openapi.New(openapi.Options{UI: "redoc"})}})
	if err == nil || !strings.Contains(err.Error(), `the documentation's UI is "redoc"`) {
		t.Errorf("the error is %v", err)
	}
}

func TestThePathsCanBeMoved(t *testing.T) {
	t.Run("by the options", func(t *testing.T) {
		client, _ := app(t, openapi.Options{Path: "reference", SpecPath: "/reference/spec.json/", UI: openapi.SwaggerUI}, nil)

		page := client.Get("/reference").AssertOK()
		if !strings.Contains(page.Body, `data-document="/reference/spec.json"`) {
			t.Errorf("the page doesn't load the moved document:\n%s", page.Body)
		}
		client.Get("/reference/spec.json").AssertNotFound().AssertJSONPath("message", "The OpenAPI document hasn't been generated. Run the openapi:generate command.")
		client.Get("/docs/api").AssertNotFound()
		client.Get("/docs/openapi.json").AssertNotFound()
	})

	t.Run("but not to the same path", func(t *testing.T) {
		_, err := laravel.New(laravel.Options{Packages: []laravel.Package{openapi.New(openapi.Options{Path: "/docs", SpecPath: "docs/"})}})
		if err == nil || !strings.Contains(err.Error(), "both served at /docs") {
			t.Errorf("the error is %v", err)
		}
	})
}

func TestTheRoutesCanBeLeftOut(t *testing.T) {
	t.Run("by the option", func(t *testing.T) {
		client, _ := app(t, openapi.Options{Disabled: true}, nil)
		client.Get("/docs/api").AssertNotFound()
		client.Get("/docs/openapi.json").AssertNotFound()
		client.Get("/docs/api/assets/init.js").AssertNotFound()
		client.Command("list").AssertSuccessful().AssertOutputContains("openapi:generate")
	})

	t.Run("by the environment", func(t *testing.T) {
		client, _ := app(t, openapi.Options{}, map[string]string{"OPENAPI_DOCS": "false"})
		client.Get("/docs/api").AssertNotFound()
	})

	t.Run("and put back by the environment", func(t *testing.T) {
		client, _ := app(t, openapi.Options{Disabled: true}, map[string]string{"OPENAPI_DOCS": "true"})
		client.Get("/docs/api").AssertOK()
	})
}

func TestMiddlewareGuardsTheRoutes(t *testing.T) {
	staffOnly := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if r.Header.Get("X-Staff") == "" {
			return web.Abort(403)
		}

		return next(r)
	})
	client, _ := app(t, openapi.Options{Middleware: []web.Middleware{staffOnly}}, nil)

	client.Get("/docs/api").AssertForbidden()
	client.Get("/docs/openapi.json").AssertForbidden()
	client.Get("/docs/api/assets/init.js").AssertForbidden()
	client.WithHeader("X-Staff", "1").Get("/docs/api").AssertOK()
}

func TestTheDocumentIsServedFromTheBinaryOrTheDisk(t *testing.T) {
	embedded := fstest.MapFS{"api.json": {Data: []byte(`{"from":"the binary"}`)}}

	t.Run("embedded", func(t *testing.T) {
		client, root := app(t, openapi.Options{Output: "storage/api.json", Spec: embedded}, nil)
		write(t, filepath.Join(root, "storage/api.json"), `{"from":"the disk"}`)

		res := client.Get("/docs/openapi.json").AssertOK().AssertHeader("Content-Type", "application/json")
		if res.Body != `{"from":"the binary"}` {
			t.Errorf("the body is %s", res.Body)
		}
	})

	t.Run("on disk until the embedded one is generated", func(t *testing.T) {
		client, root := app(t, openapi.Options{Spec: fstest.MapFS{}}, nil)
		write(t, filepath.Join(root, "docs/openapi.json"), `{"from":"the disk"}`)

		res := client.Get("/docs/openapi.json").AssertOK().AssertHeader("Content-Type", "application/json")
		if res.Body != `{"from":"the disk"}` {
			t.Errorf("the body is %s", res.Body)
		}
	})

	t.Run("not generated", func(t *testing.T) {
		client, _ := app(t, openapi.Options{}, nil)
		client.Get("/docs/openapi.json").AssertNotFound().AssertJSONPath("message", "The OpenAPI document hasn't been generated. Run the openapi:generate command.")
	})
}

// The document's route answers in JSON whoever asks, since its URL says
// JSON: a browser's fetch and curl send no Accept header for it. A
// document that isn't there is a 404 that says how to make one. One that
// is there and can't be read is a 500 that says nothing of why, which is
// reported instead.
func TestTheDocumentsRouteFailsInJSON(t *testing.T) {
	// asked sends the request as a client that asks for JSON does, and as
	// one that doesn't.
	asked := func(t *testing.T, client *laraveltest.Client, check func(t *testing.T, res *webtest.Response)) {
		t.Helper()
		t.Run("to a client that asks for JSON", func(t *testing.T) {
			check(t, client.WithHeader("Accept", "application/json").Get("/docs/openapi.json"))
		})
		t.Run("to a client that asks for a page", func(t *testing.T) {
			check(t, client.WithHeader("Accept", "text/html").Get("/docs/openapi.json"))
		})
	}
	// unreadable is an application whose document is a directory.
	unreadable := func(t *testing.T, options openapi.Options, debug bool) (*laraveltest.Client, string) {
		t.Helper()

		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "docs/openapi.json"), 0o755); err != nil {
			t.Fatal(err)
		}

		return laraveltest.New(t, laravel.Options{
			Packages: []laravel.Package{openapi.New(options)},
			Configure: func(cfg *config.Config, _ *config.Env) {
				cfg.App.BasePath, cfg.App.Debug = root, debug
			},
		}, laraveltest.Env(map[string]string{"DATABASE_URL": ""})), root
	}

	t.Run("not generated", func(t *testing.T) {
		client, _ := app(t, openapi.Options{}, nil)
		asked(t, client, func(t *testing.T, res *webtest.Response) {
			res.AssertNotFound().AssertHeader("Content-Type", "application/json")
			if want := `{"message":"The OpenAPI document hasn't been generated. Run the openapi:generate command."}`; res.Body != want {
				t.Errorf("the body is %s, want %s", res.Body, want)
			}
		})
	})

	t.Run("unreadable", func(t *testing.T) {
		client, root := unreadable(t, openapi.Options{}, false)
		asked(t, client, func(t *testing.T, res *webtest.Response) {
			res.AssertInternalServerError().AssertHeader("Content-Type", "application/json")
			if want := `{"message":"Server Error"}`; res.Body != want {
				t.Errorf("the body is %s, want %s", res.Body, want)
			}
			// The cause is for the log and the error tracker, in the words
			// of the system the application runs on.
			_, cause := os.ReadFile(filepath.Join(root, "docs/openapi.json"))
			if want := "openapi: reading the document: " + fmt.Sprint(cause); len(res.Reported) != 1 || res.Reported[0].Error() != want {
				t.Errorf("the application reported %v, want %q", res.Reported, want)
			}
		})
	})

	t.Run("unreadable, in debug mode", func(t *testing.T) {
		client, root := unreadable(t, openapi.Options{}, true)
		asked(t, client, func(t *testing.T, res *webtest.Response) {
			res.AssertInternalServerError().AssertHeader("Content-Type", "application/json")
			_, cause := os.ReadFile(filepath.Join(root, "docs/openapi.json"))
			var body struct{ Message string }
			if err := json.Unmarshal([]byte(res.Body), &body); err != nil || body.Message != "openapi: reading the document: "+fmt.Sprint(cause) {
				t.Errorf("the body is %s, want the read's error, %q", res.Body, cause)
			}
		})
	})

	// An error of the application's own file system that chooses a status
	// and a response, as Laravel lets an error do, is still the document
	// failing to be read: a 500, and nothing of the error's.
	t.Run("unreadable by the application's file system", func(t *testing.T) {
		client, _ := unreadable(t, openapi.Options{Spec: lockedFS{}}, false)
		asked(t, client, func(t *testing.T, res *webtest.Response) {
			res.AssertInternalServerError().AssertHeader("Content-Type", "application/json")
			if want := `{"message":"Server Error"}`; res.Body != want {
				t.Errorf("the body is %s, want %s", res.Body, want)
			}
		})
	})
}

// lockedFS is a file system whose every file fails to open with an error
// that asks to be a 403 with a body of its own.
type lockedFS struct{}

func (lockedFS) Open(string) (fs.File, error) { return nil, lockedError{} }

type lockedError struct{}

func (lockedError) Error() string   { return "the vault at vault.internal:8200 is sealed" }
func (lockedError) StatusCode() int { return http.StatusForbidden }
func (lockedError) Respond(*web.Request) *web.Response {
	return web.Text("the vault at vault.internal:8200 is sealed").WithStatus(http.StatusForbidden)
}

func TestThePackageSeesEveryRoute(t *testing.T) {
	pkg := openapi.New()
	if routes := pkg.Routes(); routes != nil {
		t.Errorf("a package that isn't installed has the routes %v", routes)
	}
	if _, _, err := pkg.Generate("."); err == nil {
		t.Error("a package that isn't installed generated a document")
	}

	// The application's routes are registered after the package's, and the
	// package still lists them.
	laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}, Routes: laravel.Routes{
		API: func(route *routing.Router, _ *config.Config) { route.Get("/orders", listOrders) },
	}}, laraveltest.Env(map[string]string{"DATABASE_URL": ""}))

	var uris []string
	for _, route := range pkg.Routes() {
		uris = append(uris, route.URI)
	}
	for _, want := range []string{"/api/orders", "/docs/api", "/docs/openapi.json"} {
		found := false
		for _, uri := range uris {
			found = found || strings.TrimPrefix(uri, "/") == strings.TrimPrefix(want, "/")
		}
		if !found {
			t.Errorf("the routes %v don't include %s", uris, want)
		}
	}
}

func listOrders(*web.Request) *web.Response { return web.JSON([]string{}) }

// A document that can't be encoded is an error from Report, and no part of
// a Report.
//
// Go's encoder refuses JSON nested more than 10,000 deep, and its decoder
// reads exactly that much. So an //openapi:example of 10,000 arrays, one
// inside the next, is valid JSON that the generator reads, and it is then
// one value too deep to write: the document holds it inside a schema, in
// a response, in a path. The depth is the standard library's limit, which
// is why the test asks for an error and not for the library's words. An
// example a level deeper wouldn't be read at all, and would be a warning.
func TestADocumentThatCantBeEncodedIsAnErrorAndNoReport(t *testing.T) {
	// The handler is a function of this test, and the application's source
	// declares it again in a package of the same path, for the generator to
	// read: the module's requirements are this one's, which has Laravel.
	root := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum"} {
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		// Without the line's end, which is \r\n in a Windows checkout.
		module := strings.Replace(string(content), "module github.com/webville-dev/laravel-go-openapi", "module github.com/webville-dev/laravel-go-openapi_test", 1)
		if name == "go.mod" && module == string(content) {
			t.Fatal("go.mod doesn't declare the module github.com/webville-dev/laravel-go-openapi")
		}
		write(t, filepath.Join(root, name), module)
	}
	const depth = 10_000
	write(t, filepath.Join(root, "nested.go"), `package openapi_test

import "go.laravel.com/web"

type nested struct {
	//openapi:example `+strings.Repeat("[", depth)+strings.Repeat("]", depth)+`
	Value any `+"`json:\"value\"`"+`
}

func showNested(*web.Request) *web.Response { return web.JSON(nested{}) }
`)

	pkg := openapi.New()
	laraveltest.New(t, laravel.Options{
		Packages:  []laravel.Package{pkg},
		Configure: func(cfg *config.Config, _ *config.Env) { cfg.App.BasePath = root },
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) { route.Get("/nested", showNested) },
		},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": ""}))

	report, err := pkg.Report(root)
	if report != nil {
		t.Errorf("Report returned a report with %d bytes of document beside its error", len(report.Document))
	}
	// An error from loading the source would have another start.
	if err == nil || !strings.HasPrefix(err.Error(), "openapi: encoding the document: ") {
		t.Fatalf("the error is %.200q, want one that starts %q", fmt.Sprint(err), "openapi: encoding the document: ")
	}
	if errors.Unwrap(err) == nil {
		t.Errorf("the error %.200q wraps no cause", err)
	}
}

func showNested(*web.Request) *web.Response { return web.JSON(nil) }

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
