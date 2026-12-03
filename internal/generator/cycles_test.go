package generator_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/web"

	"github.com/webville-dev/laravel-go-openapi/internal/generator"
)

// inChild is set for the test process that reads one case of
// TestATypeThatComesRoundToItselfIsDocumented.
const inChild = "OPENAPI_TEST_CYCLE_CHILD"

// childStack is the most stack a case's process may use. A walk that
// never ends runs out of it in a moment, where Go's own limit of a
// gigabyte takes seconds to reach and writes as much to say so. It is far
// more than loading the fixture needs.
const childStack = 32 << 20

// A type can hold itself with no struct between, and a directive can name
// its own type. Both compile, and a walk that follows either without
// remembering where it has been never ends: the stack overflows, which no
// recover catches, and the process that asked for the document dies.
//
// So each case is read in a process of its own, which the test starts and
// waits for. One that overflows or hangs there fails its case here, with
// what it printed, and the other tests go on.
func TestATypeThatComesRoundToItselfIsDocumented(t *testing.T) {
	const file = "handlers/cycles/cycles.go"
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	answer := func(doc document, path string) any {
		return doc.at("paths", path, "get", "responses", "200", "content", "application/json", "schema")
	}
	// component returns the name of the component that schema refers to.
	component := func(t *testing.T, schema any) string {
		t.Helper()

		object, _ := schema.(map[string]any)
		name, ok := strings.CutPrefix(asString(object["$ref"]), "#/components/schemas/")
		if !ok || len(object) != 1 {
			t.Fatalf("the schema is %v, want a reference to a component", schema)
		}

		return name
	}

	cases := []struct {
		name   string
		routes []web.Route
		check  func(t *testing.T, doc document)
	}{
		{
			name:   "a map of itself",
			routes: []web.Route{get("/api/tree", "fixture/handlers/cycles.ShowTree")},
			check: func(t *testing.T, doc document) {
				equal(t, "the response", answer(doc, "/api/tree"), ref("Tree"))
				equal(t, "Tree", doc.schema("Tree"), map[string]any{
					"type": "object", "description": "A tree of named branches.", "additionalProperties": ref("Tree"),
				})
				doc.wantWarnings()
			},
		},
		{
			name:   "a slice of itself",
			routes: []web.Route{get("/api/forest", "fixture/handlers/cycles.ShowForest")},
			check: func(t *testing.T, doc document) {
				equal(t, "the response", answer(doc, "/api/forest"), ref("Forest"))
				equal(t, "Forest", doc.schema("Forest"), map[string]any{
					"type": "array", "description": "A list of forests.", "items": ref("Forest"),
				})
				doc.wantWarnings()
			},
		},
		{
			// The first of the two that is read is the component. The
			// other is written out where it is used, and refers to it.
			name: "a map and a slice of each other",
			routes: []web.Route{
				get("/api/shelves", "fixture/handlers/cycles.ShowShelves"),
				get("/api/rows", "fixture/handlers/cycles.ShowRows"),
			},
			check: func(t *testing.T, doc document) {
				rows := map[string]any{"type": "array", "items": ref("Shelves")}
				equal(t, "the shelves' response", answer(doc, "/api/shelves"), ref("Shelves"))
				equal(t, "Shelves' type", doc.schema("Shelves", "type"), "object")
				equal(t, "Shelves' values", doc.schema("Shelves", "additionalProperties"), rows)
				equal(t, "the rows' response", answer(doc, "/api/rows"), rows)
				equal(t, "a component for Rows", doc.schema("Rows"), nil)
				doc.wantWarnings()
			},
		},
		{
			name:   "an array of pointers to itself",
			routes: []web.Route{get("/api/ring", "fixture/handlers/cycles.ShowRing")},
			check: func(t *testing.T, doc document) {
				equal(t, "the response", answer(doc, "/api/ring"), ref("Ring"))
				equal(t, "Ring's items", doc.schema("Ring", "items"), map[string]any{"anyOf": []any{ref("Ring"), map[string]any{"type": "null"}}})
				equal(t, "Ring's length", doc.schema("Ring", "maxItems"), 1)
				doc.wantWarnings()
			},
		},
		{
			name:   "a generic slice of itself",
			routes: []web.Route{get("/api/nested", "fixture/handlers/cycles.ShowNested")},
			check: func(t *testing.T, doc document) {
				equal(t, "the response", answer(doc, "/api/nested"), ref("NestedInt"))
				equal(t, "NestedInt's items", doc.schema("NestedInt", "items"), ref("NestedInt"))
				doc.wantWarnings()
			},
		},
		{
			// A request's schema isn't a response's, so the type is a
			// component of each, and each refers to itself.
			name:   "a slice of a struct that holds it, read and written",
			routes: []web.Route{post("/api/menu", "fixture/handlers/cycles.SaveMenu")},
			check: func(t *testing.T, doc document) {
				read := component(t, doc.schema("StoreMenu", "properties", "menu"))
				written := component(t, doc.at("paths", "/api/menu", "post", "responses", "200", "content", "application/json", "schema"))
				if read == written {
					t.Errorf("the request and the response are both %s, want a component of each", read)
				}
				for _, name := range []string{read, written} {
					equal(t, name+"'s type", doc.schema(name, "type"), "array")
					equal(t, name+"'s items' items", doc.schema(name, "items", "properties", "items"), ref(name))
				}
				equal(t, "what a written item must have", doc.schema(written, "items", "required"), []string{"label"})
				equal(t, "what a read item must have", doc.schema(read, "items", "required"), nil)
				doc.wantWarnings()
			},
		},
		{
			// Nothing but pointers is no JSON at all, so there is nothing
			// for a component to say.
			name:   "pointers to themselves",
			routes: []web.Route{get("/api/pointed", "fixture/handlers/cycles.ShowPointed")},
			check: func(t *testing.T, doc document) {
				equal(t, "the response", answer(doc, "/api/pointed"), ref("Pointed"))
				equal(t, "a pointer to itself", doc.schema("Pointed", "properties", "next"), map[string]any{})
				equal(t, "two pointers to each other", doc.schema("Pointed", "properties", "ping"), map[string]any{})
				equal(t, "the components", componentNames(doc), []string{"Pointed"})
				doc.wantWarnings(
					file+":46: GET /api/pointed: Ptr comes round to itself with no list, map, or struct between",
					file+":47: GET /api/pointed: Ping comes round to itself with no list, map, or struct between",
				)
			},
		},
		{
			name:   "a directive that names its own type",
			routes: []web.Route{get("/api/self", "fixture/handlers/cycles.ShowSelf")},
			check: func(t *testing.T, doc document) {
				equal(t, "the property", doc.at("paths", "/api/self", "get", "responses", "200", "content", "application/json", "schema", "properties", "self"),
					map[string]any{"description": "Says it is itself."})
				equal(t, "the components", componentNames(doc), []string{})
				doc.wantWarnings(file + ":52: GET /api/self: Self comes round to itself with no list, map, or struct between")
			},
		},
		{
			// An Egg is a Chicken or an integer, and the Chicken it is asked
			// for is the one being read: that member accepts any value, so
			// neither union can be a oneOf.
			name:   "two directives that name each other's types",
			routes: []web.Route{get("/api/chicken", "fixture/handlers/cycles.ShowChicken")},
			check: func(t *testing.T, doc document) {
				property, _ := doc.at("paths", "/api/chicken", "get", "responses", "200", "content", "application/json", "schema", "properties", "chicken").(map[string]any)
				equal(t, "the property", property["anyOf"], []any{
					map[string]any{"anyOf": []any{map[string]any{}, map[string]any{"type": "integer", "format": "int64"}}},
					map[string]any{"type": "string"},
				})
				equal(t, "the components", componentNames(doc), []string{})
				doc.wantWarnings(file + ":60: GET /api/chicken: Chicken comes round to itself with no list, map, or struct between")
			},
		},
		{
			// A list of itself is a shape, so the directive's type is a
			// component as a slice of itself is.
			name:   "a directive that names a list of its own type",
			routes: []web.Route{get("/api/nest", "fixture/handlers/cycles.ShowNest")},
			check: func(t *testing.T, doc document) {
				equal(t, "the property", doc.at("paths", "/api/nest", "get", "responses", "200", "content", "application/json", "schema", "properties", "nest"), ref("Nest"))
				equal(t, "Nest", doc.schema("Nest", "oneOf"), []any{
					map[string]any{"type": "array", "items": ref("Nest")},
					map[string]any{"type": "string"},
				})
				doc.wantWarnings()
			},
		},
		{
			// Whether a Left could pass for a Right depends on whether
			// its next could, which is the same question again: they
			// might, so the two aren't a oneOf.
			name:   "two responses that each require their own type",
			routes: []web.Route{get("/api/either", "fixture/handlers/cycles.Either")},
			check: func(t *testing.T, doc document) {
				equal(t, "the response", answer(doc, "/api/either"), map[string]any{"anyOf": []any{ref("Left"), ref("Right")}})
				equal(t, "Left's next", doc.schema("Left", "properties", "next"), ref("Left"))
				equal(t, "Right's next", doc.schema("Right", "properties", "next"), ref("Right"))
				doc.wantWarnings()
			},
		},
		{
			// A type that is used twice isn't one that holds itself.
			name:   "a named map that a struct holds three times",
			routes: []web.Route{get("/api/pair", "fixture/handlers/cycles.ShowPair")},
			check: func(t *testing.T, doc document) {
				labels := map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}
				equal(t, "the first", doc.schema("Pair", "properties", "left"), labels)
				equal(t, "the second", doc.schema("Pair", "properties", "right"), labels)
				equal(t, "the list", doc.schema("Pair", "properties", "both", "items"), labels)
				equal(t, "the components", componentNames(doc), []string{"Pair"})
				doc.wantWarnings()
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if os.Getenv(inChild) == "" {
				runInChild(t)

				return
			}

			debug.SetMaxStack(childStack)
			doc := documentOf(t, generator.Config{}, c.routes...)
			c.check(t, doc)
			doc.wantReferencesResolved()
		})
	}
}

// runInChild runs the calling test alone in a process of its own, and
// fails it unless that process passes within two minutes.
func runInChild(t *testing.T) {
	t.Helper()

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	// A test's name is matched a level at a time.
	pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(t.Name()), "/", "$/^") + "$"
	child := exec.CommandContext(ctx, binary, "-test.run="+pattern, "-test.count=1")
	child.Env = append(os.Environ(), inChild+"=1")
	output, err := child.CombinedOutput()

	// A stack that overflowed is printed in thousands of lines, of which
	// the first say what happened.
	lines := strings.SplitAfter(string(output), "\n")
	said := strings.Join(lines[:min(len(lines), 40)], "")
	switch {
	case ctx.Err() != nil:
		t.Fatalf("the process hadn't ended after two minutes:\n%s", said)
	case err != nil:
		t.Fatalf("the process failed: %v\n%s", err, said)
	case bytes.Contains(output, []byte("no tests to run")):
		t.Fatalf("the process ran no test for %s:\n%s", pattern, said)
	}
}

// componentNames returns the names of the document's component schemas,
// sorted.
func componentNames(doc document) []string {
	schemas, _ := doc.at("components", "schemas").(map[string]any)
	names := make([]string, 0, len(schemas))
	for name := range schemas {
		names = append(names, name)
	}
	slices.Sort(names)

	return names
}

// wantReferencesResolved fails the test for each $ref in the document
// that names no component.
func (d document) wantReferencesResolved() {
	d.t.Helper()

	var visit func(value any)
	visit = func(value any) {
		switch value := value.(type) {
		case []any:
			for _, one := range value {
				visit(one)
			}
		case map[string]any:
			if target, ok := value["$ref"].(string); ok {
				name, local := strings.CutPrefix(target, "#/components/schemas/")
				if !local || d.schema(name) == nil {
					d.t.Errorf("the reference %s names no component", target)
				}
			}
			for _, one := range value {
				visit(one)
			}
		}
	}
	visit(d.root)
}

func asString(value any) string {
	text, _ := value.(string)

	return text
}
