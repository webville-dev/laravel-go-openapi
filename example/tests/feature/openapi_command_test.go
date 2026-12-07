package feature_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/tests"
)

func TestTheCommandWritesTheCommittedDocument(t *testing.T) {
	committed, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatal(err)
	}
	client := tests.New(t)

	t.Run("to a file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "nested", "api.json")
		client.Command("openapi:generate --output " + path).AssertSuccessful().AssertErrorOutputContains("Wrote " + path)

		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(written) != string(committed) {
			t.Error("the written document isn't the committed one")
		}
	})

	t.Run("to standard output", func(t *testing.T) {
		result := client.Command("openapi:generate --stdout").AssertSuccessful()
		if result.Stdout != string(committed) {
			t.Error("the printed document isn't the committed one")
		}
	})
}

// A document that no longer matches the source fails the check, which is
// what stops a pull request that changed the API without regenerating it.
func TestTheCheckFailsWhenTheDocumentIsOutOfDate(t *testing.T) {
	committed, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatal(err)
	}
	client := tests.New(t)

	stale := filepath.Join(t.TempDir(), "openapi.json")
	old := strings.Replace(string(committed), `"maxItems": 5`, `"maxItems": 4`, 1)
	if err := os.WriteFile(stale, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("openapi:generate --check --output " + stale).
		AssertFailed().
		AssertOutputContains(`"maxItems": 4`).
		AssertOutputContains(`"maxItems": 5`).
		AssertErrorOutputContains("is out of date: run openapi:generate and commit it")

	if after, _ := os.ReadFile(stale); string(after) != old {
		t.Error("the check rewrote the document")
	}

	client.Command("openapi:generate --check --output " + filepath.Join(t.TempDir(), "none.json")).
		AssertFailed().
		AssertErrorOutputContains("doesn't exist: run openapi:generate and commit it")
}

// A route the generator can't read is a warning, and an error under
// --strict.
func TestStrictFailsOnWhatTheGeneratorCannotRead(t *testing.T) {
	withClosure := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		api := options.Routes.API
		options.Routes.API = func(route *routing.Router, cfg *config.Config) {
			api(route, cfg)
			route.Get("/ping", func(*web.Request) *web.Response { return web.JSON("pong") })
		}
	})
	client := tests.New(t, withClosure)

	const warning = "isn't in a package whose source could be read"
	client.Command("openapi:generate --stdout").AssertSuccessful().
		AssertErrorOutputContains("GET /api/ping: the handler app/tests/feature_test.").
		AssertErrorOutputContains(warning).
		AssertOutputContains(`"/api/ping"`)
	strict := client.Command("openapi:generate --stdout --strict").
		AssertFailed().
		AssertErrorOutputContains("GET /api/ping: the handler app/tests/feature_test.").
		AssertErrorOutputContains(warning).
		AssertErrorOutputContains("1 part of the API couldn't be read from the source, and --strict allows none")
	if strict.Stdout != "" {
		t.Errorf("the failed command still printed a document:\n%s", strict.Stdout)
	}
}

// The command counts the operations without a summary on standard error,
// and --undocumented lists their handlers. Nothing is a warning unless the
// application asks with RequireSummaries.
func TestTheCommandCountsMissingSummaries(t *testing.T) {
	tests.New(t).Command("openapi:generate --stdout --strict").AssertSuccessful().AssertErrorOutputMissing("have no summary")

	withClosure := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		api := options.Routes.API
		options.Routes.API = func(route *routing.Router, cfg *config.Config) {
			api(route, cfg)
			route.Get("/ping", func(*web.Request) *web.Response { return web.JSON("pong") })
		}
	})
	client := tests.New(t, withClosure)

	counted := client.Command("openapi:generate --stdout").AssertSuccessful().
		AssertErrorOutputContains("operations have no summary: --undocumented lists their handlers")
	if strings.Contains(counted.Stdout, "have no summary") {
		t.Errorf("the count is in the document's output")
	}
	client.Command("openapi:generate --undocumented").AssertSuccessful().
		AssertErrorOutputContains("1 of ").
		AssertErrorOutputContains("(GET /api/ping)")
}

// --undocumented is a report: it writes no document, and says so when
// nothing is missing.
func TestUndocumentedOnlyReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openapi.json")
	result := tests.New(t).Command("openapi:generate --undocumented --output " + path).
		AssertSuccessful().
		AssertErrorOutputContains("operations have a summary.").
		AssertErrorOutputMissing("Wrote ")
	if result.Stdout != "" {
		t.Errorf("the report printed a document:\n%s", result.Stdout)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the report wrote %s", path)
	}
}
