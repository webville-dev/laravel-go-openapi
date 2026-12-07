package generator_test

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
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
	// The route table has a handler with type parameters without its type
	// arguments: see routes.Register in the fixture.
	{URI: "/api/lists", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/generics.List[...]", JSON: true},
	{URI: "/api/boxes", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/generics.Box[...].Show-fm", JSON: true},
	{URI: "/api/many/products", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/generics.Many[...]", JSON: true},
	{URI: "/api/many/orders", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/generics.Many[...]", JSON: true},
	{URI: "/api/crates/product", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/generics.Crate[...].Show-fm", JSON: true},
	{URI: "/api/squads", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/inline.Index", JSON: true},
	{URI: "/api/squads", Methods: []string{"POST"}, Handler: "fixture/handlers/inline.Store", JSON: true},
	{URI: "/api/squads/create", Methods: []string{"POST"}, Handler: "fixture/handlers/inline.Create", JSON: true},
	{URI: "/api/squads/rename", Methods: []string{"POST"}, Handler: "fixture/handlers/inline.Rename", JSON: true},
	{URI: "/api/squads/bagged", Methods: []string{"POST"}, Handler: "fixture/handlers/inline.Bagged", JSON: true},
	{URI: "/api/squads/search", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/inline.Search", JSON: true},
	{URI: "/api/squads/spread", Methods: []string{"POST"}, Handler: "fixture/handlers/inline.Spread", JSON: true},
	{URI: "/api/squads/held", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/inline.Held", JSON: true},
	{URI: "/api/jobs/unread", Methods: []string{"GET", "HEAD"}, Handler: "fixture/handlers/headers.Unread", JSON: true},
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

	cfg.Dir = generator.Fixture(t, "app")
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
		warnings.WriteString(warning.String())
		warnings.WriteByte('\n')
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

// Source that can't be loaded is an error, and each way of failing says
// which it is: none of them is the source not compiling but the last.
func TestSourceThatCantBeLoadedIsAnErrorThatSaysWhy(t *testing.T) {
	failure := func(t *testing.T, dir string) error {
		t.Helper()

		result, err := generator.Generate(withDefaults(generator.Config{Dir: dir}), routes)
		if err == nil || result != nil {
			t.Fatalf("the result is %v and the error is %v, want no result and an error", result, err)
		}

		return err
	}

	t.Run("a directory that isn't there", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "gone")
		err := failure(t, dir)

		if !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "openapi: reading the application's source in "+dir+": ") {
			t.Errorf("the error is %q, want one that names the directory and wraps fs.ErrNotExist", err)
		}
	})

	t.Run("a file where the directory would be", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "main.go")
		if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := failure(t, file)

		if want := "openapi: reading the application's source in " + file + ": it isn't a directory"; err.Error() != want {
			t.Errorf("the error is %q, want %q", err, want)
		}
	})

	t.Run("a directory outside any module", func(t *testing.T) {
		dir := t.TempDir()
		err := failure(t, dir)

		if want := "openapi: " + dir + " isn't in a Go module, so its packages can't be loaded: there is no go.mod there or in a directory above it"; err.Error() != want {
			t.Errorf("the error is %q, want %q", err, want)
		}
	})

	t.Run("no go command", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		t.Setenv("GOPACKAGESDRIVER", "off")
		err := failure(t, generator.Fixture(t, "app"))

		if !errors.Is(err, exec.ErrNotFound) || !strings.HasPrefix(err.Error(), "openapi: reading the application's source needs the go command, which isn't on the PATH: ") {
			t.Errorf("the error is %q, want one that names the go command and wraps exec.ErrNotFound", err)
		}
	})

	t.Run("source that doesn't compile", func(t *testing.T) {
		dir := t.TempDir()
		for name, content := range map[string]string{
			"go.mod": "module shop\n\ngo 1.27\n",
			"bad.go": "package shop\n\nfunc F() int { return \"x\" }\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		err := failure(t, dir)

		// go list and the type checker both report the mistake. It is
		// there once, in the type checker's words, which have the file's
		// whole path.
		want := "openapi: the application's source doesn't compile, so its handlers can't be read:\n" +
			filepath.Join(dir, "bad.go") + `:3:23: cannot use "x" (untyped string constant) as int value in return statement`
		if err.Error() != want {
			t.Errorf("the error is\n%s\nwant\n%s", err, want)
		}
	})
}

// A handler whose package has no source to read, such as one that a test
// registered, costs its own route a warning and not the whole document.
func TestAHandlerWithoutSourceIsAWarning(t *testing.T) {
	result, err := generator.Generate(withDefaults(generator.Config{Dir: generator.Fixture(t, "app")}), []web.Route{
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
