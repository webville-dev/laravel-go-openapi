package openapi_test

import (
	"maps"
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

func TestTheOptionAndTheEnvironmentChooseTheUI(t *testing.T) {
	cases := []struct {
		name   string
		option openapi.UI
		env    string
		want   string
		not    string
	}{
		{"Scalar unless told otherwise", "", "", scalarScript, "swagger-ui"},
		{"the Scalar option", openapi.Scalar, "", scalarScript, "swagger-ui"},
		{"the Swagger UI option", openapi.SwaggerUI, "", swaggerScript, "scalar"},
		{"the variable alone", "", "swagger", swaggerScript, "scalar"},
		{"the variable over the option", openapi.SwaggerUI, "scalar", scalarScript, "swagger-ui"},
		{"the variable in capitals", openapi.Scalar, "SWAGGER", swaggerScript, "scalar"},
		{"the variable as swagger-ui", "", "swagger-ui", swaggerScript, "scalar"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{}
			if tc.env != "" {
				env["OPENAPI_UI"] = tc.env
			}
			client, _ := app(t, openapi.Options{Title: "Shop", UI: tc.option}, env)

			page := client.Get("/docs/api").AssertOK()
			for _, want := range []string{tc.want, `url: "/docs/openapi.json"`, "<title>Shop documentation</title>"} {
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
	for name, options := range map[string]laravel.Options{
		"from the option": {Packages: []laravel.Package{openapi.New(openapi.Options{UI: "redoc"})}},
		"from the variable": {
			Packages: []laravel.Package{openapi.New()},
			Env:      config.NewEnv(map[string]string{"OPENAPI_UI": "redoc"}),
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := laravel.New(options)
			if err == nil || !strings.Contains(err.Error(), `the documentation's UI is "redoc"`) {
				t.Errorf("the error is %v", err)
			}
		})
	}
}

func TestThePathsCanBeMoved(t *testing.T) {
	t.Run("by the options", func(t *testing.T) {
		client, _ := app(t, openapi.Options{Path: "reference", SpecPath: "/reference/spec.json/", UI: openapi.SwaggerUI}, nil)

		page := client.Get("/reference").AssertOK()
		if !strings.Contains(page.Body, `url: "/reference/spec.json"`) {
			t.Errorf("the page doesn't load the moved document:\n%s", page.Body)
		}
		client.Get("/reference/spec.json").AssertNotFound().AssertJSONPath("message", "The OpenAPI document hasn't been generated. Run the openapi:generate command.")
		client.Get("/docs/api").AssertNotFound()
		client.Get("/docs/openapi.json").AssertNotFound()
	})

	t.Run("by the environment", func(t *testing.T) {
		client, _ := app(t, openapi.Options{Path: "/reference"}, map[string]string{
			"OPENAPI_DOCS_PATH": "/developers",
			"OPENAPI_SPEC_PATH": "/developers/openapi.json",
		})

		page := client.Get("/developers").AssertOK()
		if !strings.Contains(page.Body, `url: "/developers/openapi.json"`) {
			t.Errorf("the page doesn't load the moved document:\n%s", page.Body)
		}
		client.Get("/reference").AssertNotFound()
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

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
