package generator_test

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
	"github.com/webville-dev/laravel-go-openapi/internal/spec"
)

var update = flag.Bool("update", false, "rewrite the golden files with what the generator writes now")

// routes is the fixture's route table, as App.Routes returns one.
var routes = []web.Route{
	{URI: "/", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/welcome.Show"},
	{URI: "/api/health", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.health", JSON: true},
	{URI: "/api/ping", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.API.func1", JSON: true},
	{
		URI: "/api/tickets", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/tickets.Index", JSON: true,
		Middleware: []string{"go.laravel.com/auth.Authenticate"},
	},
	{URI: "/api/tickets/recent", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/tickets.Recent", JSON: true},
	{URI: "/api/tickets/stats", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/tickets.Stats", JSON: true},
	{URI: "/api/tickets/export", Name: "tickets.export", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/tickets.(*Controller).Export-fm", JSON: true},
	{URI: "/api/tickets/{ticket}", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/tickets.Show", JSON: true},
	{
		URI: "/api/tickets", Methods: []string{"POST"}, Handler: "fixture/handlers/tickets.Store", JSON: true,
		Middleware: []string{"go.laravel.com/auth.via[fixture/models.User]", "go.laravel.com/middleware.Throttle"},
	},
	{URI: "/api/tickets/{id}", Methods: []string{"PUT", "PATCH"}, Handler: "fixture/handlers/tickets.Update", JSON: true},
	{URI: "/api/tickets/{ticket}/close", Methods: []string{"POST"}, Handler: "fixture/handlers/tickets.Close", JSON: true},
	{URI: "/api/tickets/{ticket}/name", Methods: []string{"PUT"}, Handler: "fixture/handlers/tickets.Rename", JSON: true},
	{URI: "/api/files/readme", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/files.Readme", JSON: true},
	{URI: "/api/files/{file}", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/files.Download", JSON: true},
	{
		URI: "/api/tickets/{ticket:id}/files", Methods: []string{"POST"}, Handler: "fixture/handlers/files.Store", JSON: true,
		Fields: map[string]string{"ticket": "id"},
	},
	{URI: "/api/trees", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/trees.Show", JSON: true},
	{URI: "/api/trees/branches", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/trees.Branches", JSON: true},
	{URI: "/api/anything", Handler: "fixture/routes.health", JSON: true},
	{URI: "/api/{fallback...}", Handler: "go.laravel.com.notFound", JSON: true},
}

// withDefaults fills in what the package's Options default to, as the
// package does before it calls the generator, which sets no defaults.
func withDefaults(cfg generator.Config) generator.Config {
	cfg.Title = cmp.Or(cfg.Title, "API")
	cfg.Version = cmp.Or(cfg.Version, "1.0.0")
	cfg.SessionCookie = cmp.Or(cfg.SessionCookie, "laravel_session")

	return cfg
}

func generate(t *testing.T, cfg generator.Config) *generator.Result {
	t.Helper()

	dir, err := filepath.Abs("testdata/app")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = dir
	result, err := generator.Generate(withDefaults(cfg), routes)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

// golden compares got with the golden file, or rewrites the file when the
// test runs with -update.
func golden(t *testing.T, name, got string) {
	t.Helper()

	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s is out of date: run `go test ./internal/generator -update` and review the difference.\n%s", name, difference(string(want), got))
	}
}

func difference(want, got string) string {
	wantLines, gotLines := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range min(len(wantLines), len(gotLines)) {
		if wantLines[i] != gotLines[i] {
			return fmt.Sprintf("line %d:\n- %s\n+ %s", i+1, wantLines[i], gotLines[i])
		}
	}

	return "the files differ in length"
}

func TestTheFixtureApplicationIsDocumented(t *testing.T) {
	result := generate(t, generator.Config{Title: "Fixture API", Version: "2.0.0", Servers: []string{"https://api.example.com"}})

	document, err := spec.Marshal(result.Document)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "openapi.golden.json", string(document))

	var warnings strings.Builder
	for _, warning := range result.Warnings {
		warnings.WriteString(warning.String() + "\n")
	}
	golden(t, "warnings.golden.txt", warnings.String())
}

func TestTheSameSourceGivesTheSameBytes(t *testing.T) {
	first, err := spec.Marshal(generate(t, generator.Config{}).Document)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		again, err := spec.Marshal(generate(t, generator.Config{}).Document)
		if err != nil {
			t.Fatal(err)
		}
		if string(again) != string(first) {
			t.Fatal("two runs over the same source wrote different documents")
		}
	}
}

func TestExactLengthsWritesPlainLimits(t *testing.T) {
	result := generate(t, generator.Config{ExactLengths: true})

	form, _ := result.Document.Components.Schemas.Get("StoreTicket")
	subject, _ := form.Properties.Get("subject")
	if subject.MinLength == nil || *subject.MinLength != 5 || subject.MaxLength == nil || *subject.MaxLength != 120 || subject.Pattern != "" {
		t.Errorf("subject has minLength %v, maxLength %v, and pattern %q, want 5, 120, and none", subject.MinLength, subject.MaxLength, subject.Pattern)
	}
}

func TestIncludeChoosesTheRoutes(t *testing.T) {
	result := generate(t, generator.Config{Include: func(route web.Route) bool {
		return route.URI == "/api/tickets/recent"
	}})

	if paths := result.Document.Paths.Keys(); len(paths) != 1 || paths[0] != "/api/tickets/recent" {
		t.Errorf("the document has the paths %v, want only /api/tickets/recent", paths)
	}
}

func TestSourceThatDoesntCompileIsAnError(t *testing.T) {
	_, err := generator.Generate(withDefaults(generator.Config{Dir: t.TempDir()}), routes)
	if err == nil {
		t.Fatal("generating from a directory with no Go module succeeded")
	}
}

// A handler whose package has no source to read, such as one that a test
// registered, costs its own route a warning and not the whole document.
func TestAHandlerWithoutSourceIsAWarning(t *testing.T) {
	result, err := generator.Generate(withDefaults(generator.Config{Dir: "testdata/app"}), []web.Route{
		{URI: "/api/health", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.health", JSON: true},
		{URI: "/api/gone", Methods: []string{"GET", "HEAD"}, Handler: "fixture/nowhere.Show", JSON: true},
		{URI: "/api/inline", Methods: []string{"GET", "HEAD"}, Handler: "fixture/nowhere_test.TestIt.func1", JSON: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	if paths := result.Document.Paths.Keys(); len(paths) != 3 {
		t.Errorf("the document has the paths %v, want all three routes", paths)
	}
	var warnings []string
	for _, warning := range result.Warnings {
		warnings = append(warnings, warning.String())
	}
	want := []string{
		"-: GET /api/gone: the handler fixture/nowhere.Show isn't in a package whose source could be read",
		"-: GET /api/inline: the handler is a closure, which the route table can't name: declare it as a function to document its request and responses",
	}
	if !slices.Equal(warnings, want) {
		t.Errorf("the warnings are\n%s\nwant\n%s", strings.Join(warnings, "\n"), strings.Join(want, "\n"))
	}
}
