package generator_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/web"

	"github.com/example/laravel-openapi/internal/generator"
	"github.com/example/laravel-openapi/internal/spec"
)

// document is a generated document as the JSON it is written as.
type document struct {
	t        *testing.T
	root     map[string]any
	warnings []string
}

// documentOf generates the fixture application's document for routes.
func documentOf(t *testing.T, cfg generator.Config, routes ...web.Route) document {
	t.Helper()

	dir, err := filepath.Abs("testdata/app")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir = dir
	result, err := generator.Generate(cfg, routes)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := spec.Marshal(result.Document)
	if err != nil {
		t.Fatal(err)
	}
	doc := document{t: t}
	if err := json.Unmarshal(encoded, &doc.root); err != nil {
		t.Fatal(err)
	}
	for _, warning := range result.Warnings {
		doc.warnings = append(doc.warnings, warning.String())
	}

	return doc
}

// at returns the value at a path of keys, or nil when a key is missing.
func (d document) at(path ...string) any {
	var value any = d.root
	for _, key := range path {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[key]
	}

	return value
}

// schema returns a component schema's value at a path of keys.
func (d document) schema(name string, path ...string) any {
	return d.at(append([]string{"components", "schemas", name}, path...)...)
}

// statuses returns the statuses an operation answers with.
func (d document) statuses(path, method string) []string {
	d.t.Helper()

	responses, ok := d.at("paths", path, method, "responses").(map[string]any)
	if !ok {
		d.t.Fatalf("the document has no %s %s", method, path)
	}
	var statuses []string
	for status := range responses {
		statuses = append(statuses, status)
	}
	slices.Sort(statuses)

	return statuses
}

// parameter returns one of an operation's parameters.
func (d document) parameter(path, method, name string) map[string]any {
	parameters, _ := d.at("paths", path, method, "parameters").([]any)
	for _, parameter := range parameters {
		if p := parameter.(map[string]any); p["name"] == name {
			return p
		}
	}

	return nil
}

// warned reports whether a warning says text.
func (d document) warned(text string) bool {
	return slices.ContainsFunc(d.warnings, func(warning string) bool { return strings.Contains(warning, text) })
}

// wantWarnings fails the test unless the warnings are those that say each
// of texts, in order.
func (d document) wantWarnings(texts ...string) {
	d.t.Helper()

	ok := len(d.warnings) == len(texts)
	for i := 0; ok && i < len(texts); i++ {
		ok = strings.Contains(d.warnings[i], texts[i])
	}
	if !ok {
		d.t.Errorf("the warnings are\n  %s\nwant ones that say\n  %s", strings.Join(d.warnings, "\n  "), strings.Join(texts, "\n  "))
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()

	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Errorf("%s is %s, want %s", what, g, w)
	}
}

func get(uri, handler string, middleware ...string) web.Route {
	return web.Route{URI: uri, Methods: []string{"GET", "HEAD"}, Handler: handler, Middleware: middleware, JSON: true}
}

func post(uri, handler string, middleware ...string) web.Route {
	return web.Route{URI: uri, Methods: []string{"POST"}, Handler: handler, Middleware: middleware, JSON: true}
}

func TestPatternsAreWrittenForECMA262(t *testing.T) {
	doc := documentOf(t, generator.Config{}, post("/api/teams", "fixture/handlers/patterns.Store"))

	equal(t, "slug's pattern", doc.schema("StoreTeam", "properties", "slug", "pattern"), "^[0-9A-Za-zſK]+(?:-[0-9A-Za-zſK]+)*$")
	equal(t, "key's pattern", doc.schema("StoreTeam", "properties", "key", "pattern"), "^[A-Za-zſK][0-9A-Za-zſK]{1,9}$")
	equal(t, "color's pattern", doc.schema("StoreTeam", "properties", "color", "pattern"), `^#(?:[0-9A-Fa-f]{6})$`)

	// A pattern with no translation is left out and listed, and the field's
	// other rules are still written.
	motto := doc.schema("StoreTeam", "properties", "motto").(map[string]any)
	equal(t, "motto's x-rules", motto["x-rules"], []string{`regex:(?m)^\pL+$`})
	equal(t, "motto's patterns", motto["allOf"], []map[string]string{
		{"pattern": `^[\s\x85\xA0]*[\s\S]{0,40}[\s\x85\xA0]*$`},
		{"pattern": `^[^\t\n\f\r ]`},
	})
	doc.wantWarnings(`handlers/patterns/patterns.go:26: POST /api/teams: the pattern (?m)^\pL+$ can't be written as an ECMA-262 pattern ((?m) anchors a line, which the two dialects can't both say): it is listed in x-rules instead`)
}

// Every pattern in a document must compile in Node with the u flag, the
// generator's own among them.
func TestEveryPatternCompilesInNode(t *testing.T) {
	path, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node isn't installed, and the patterns must be checked in CI")
		}
		t.Skip("Node isn't installed")
	}

	everything := append(slices.Clone(routes), fixes...)
	var patterns []string
	for _, cfg := range []generator.Config{{}, {ExactLengths: true}} {
		var find func(value any)
		find = func(value any) {
			switch value := value.(type) {
			case map[string]any:
				if pattern, ok := value["pattern"].(string); ok {
					patterns = append(patterns, pattern)
				}
				for _, inner := range value {
					find(inner)
				}
			case []any:
				for _, inner := range value {
					find(inner)
				}
			}
		}
		find(documentOf(t, cfg, everything...).root)
	}
	slices.Sort(patterns)
	patterns = slices.Compact(patterns)
	if len(patterns) < 10 {
		t.Fatalf("the documents have only %d patterns", len(patterns))
	}

	const script = `
let failed = false
for (const pattern of JSON.parse(require("fs").readFileSync(0, "utf8"))) {
  try { new RegExp(pattern, "u") } catch (e) { console.log(pattern + ": " + e.message); failed = true }
}
process.exit(failed ? 1 : 0)`
	input, _ := json.Marshal(patterns)
	cmd := exec.Command(path, "-e", script)
	cmd.Stdin = strings.NewReader(string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("Node can't compile %s", out)
	}
	t.Log(fmt.Sprintf("%d patterns compile", len(patterns)))
}

// fixes are the routes of the fixture application that the tests in this
// file document, beside the routes of the golden document.
var fixes = []web.Route{
	post("/api/teams", "fixture/handlers/patterns.Store"),
}
