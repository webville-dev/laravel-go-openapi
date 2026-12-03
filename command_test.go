package openapi_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	openapi "github.com/webville-dev/laravel-go-openapi"
)

// shop boots an application for the command to document: its root is a
// module with no source, so there is something to read and no database to
// reach.
func shop(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	client, root := app(t, openapi.Options{Title: "Shop"}, nil)
	write(t, filepath.Join(root, "go.mod"), "module shop\n\ngo 1.27\n")

	return client, root
}

// shopWithOrders is shop with one route, whose handler is a function of
// this test. Its source isn't in the application, so the generator can't
// read it: the route is a warning, and an operation without a summary.
func shopWithOrders(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()

	root := t.TempDir()
	write(t, filepath.Join(root, "go.mod"), "module shop\n\ngo 1.27\n")

	return laraveltest.New(t, laravel.Options{
		Packages:  []laravel.Package{openapi.New(openapi.Options{Title: "Shop"})},
		Configure: func(cfg *config.Config, _ *config.Env) { cfg.App.BasePath = root },
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) { route.Get("/orders", listOrders) },
		},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": ""})), root
}

func TestTheCommandWritesTheDocument(t *testing.T) {
	client, root := shop(t)

	client.Command("openapi:generate").AssertSuccessful().AssertErrorOutputContains("Wrote docs/openapi.json.")
	written, err := os.ReadFile(filepath.Join(root, "docs/openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), `"title": "Shop"`) {
		t.Errorf("the written document doesn't name the API:\n%s", written)
	}
	if printed := client.Command("openapi:generate --stdout").AssertSuccessful().Stdout; printed != string(written) {
		t.Errorf("the printed document isn't the written one:\n%s", printed)
	}

	client.Command("openapi:generate --output build/api.json").AssertSuccessful().AssertErrorOutputContains("Wrote build/api.json.")
	if moved, _ := os.ReadFile(filepath.Join(root, "build/api.json")); string(moved) != string(written) {
		t.Errorf("the document written to --output isn't the same:\n%s", moved)
	}
}

func TestTheCheckPassesWhileTheDocumentIsUpToDate(t *testing.T) {
	client, root := shop(t)
	path := filepath.Join(root, "docs/openapi.json")

	client.Command("openapi:generate --check").AssertExitCode(1).
		AssertErrorOutputContains("openapi: docs/openapi.json doesn't exist: run openapi:generate and commit it")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the check wrote the document")
	}

	client.Command("openapi:generate").AssertSuccessful()
	client.Command("openapi:generate --check").AssertSuccessful().AssertErrorOutputContains("docs/openapi.json is up to date.")
}

// A stale document fails the check, which shows the first line that
// differs: the line on disk, and the one the source gives now.
func TestTheCheckNamesTheFirstDifference(t *testing.T) {
	client, root := shop(t)
	path := filepath.Join(root, "docs/openapi.json")

	client.Command("openapi:generate").AssertSuccessful()
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(current), `"title": "Shop"`, `"title": "Store"`, 1)
	write(t, path, stale)

	client.Command("openapi:generate --check").AssertExitCode(1).
		AssertOutputContains("The first difference is at line 4:").
		AssertOutputContains(`-     "title": "Store",`).
		AssertOutputContains(`+     "title": "Shop",`).
		AssertErrorOutputContains("openapi: docs/openapi.json is out of date: run openapi:generate and commit it")
	if after, _ := os.ReadFile(path); string(after) != stale {
		t.Error("the check rewrote the document")
	}
}

// A check or a strict run that says no has done its work: the command
// exits 1 with its message, and nothing is reported to the application's
// error tracker, which would hear of it on every stale document in CI.
func TestAFailedCheckIsAnAnswerAndNotAFault(t *testing.T) {
	client, root := shopWithOrders(t)

	client.Command("openapi:generate --check").AssertExitCode(1).
		AssertErrorOutputContains("openapi: docs/openapi.json doesn't exist: run openapi:generate and commit it")
	client.Command("openapi:generate --strict").AssertExitCode(1).
		AssertErrorOutputContains("openapi: 1 part of the API couldn't be read from the source, and --strict allows none")

	client.Command("openapi:generate").AssertSuccessful()
	write(t, filepath.Join(root, "docs/openapi.json"), "{}\n")
	client.Command("openapi:generate --check").AssertExitCode(1).
		AssertErrorOutputContains("openapi: docs/openapi.json is out of date: run openapi:generate and commit it")

	client.AssertNothingReported()
}

func TestStrictFailsOnAWarning(t *testing.T) {
	client, root := shopWithOrders(t)

	const warning = "GET /api/orders: the handler github.com/webville-dev/laravel-go-openapi_test.listOrders isn't in a package whose source could be read"
	client.Command("openapi:generate --stdout").AssertSuccessful().AssertErrorOutputContains(warning).AssertOutputContains(`"/api/orders"`)

	strict := client.Command("openapi:generate --strict").AssertExitCode(1).
		AssertErrorOutputContains(warning).
		AssertErrorOutputContains("1 part of the API couldn't be read from the source, and --strict allows none")
	if strict.Stdout != "" {
		t.Errorf("the failed command still printed a document:\n%s", strict.Stdout)
	}
	if _, err := os.Stat(filepath.Join(root, "docs/openapi.json")); !os.IsNotExist(err) {
		t.Error("the failed command still wrote the document")
	}
}

// A file that can't be read or written is a failure, and its error says
// which file and what the command was doing with it: the system's own
// error names a path alone.
func TestAFailureToReadOrWriteTheFileSaysWhatWasBeingDone(t *testing.T) {
	t.Run("a directory that can't be made", func(t *testing.T) {
		client, root := shop(t)
		write(t, filepath.Join(root, "docs"), "a file where the directory would be")

		client.Command("openapi:generate").AssertExitCode(1).
			AssertErrorOutputContains("openapi: creating the directory of docs/openapi.json: ")
	})

	t.Run("a file that can't be checked", func(t *testing.T) {
		client, root := shop(t)
		if err := os.MkdirAll(filepath.Join(root, "docs/openapi.json"), 0o755); err != nil {
			t.Fatal(err)
		}

		client.Command("openapi:generate --check").AssertExitCode(1).
			AssertErrorOutputContains("openapi: reading docs/openapi.json: ")
	})

	t.Run("a file that can't be written", func(t *testing.T) {
		client, root := shop(t)
		if err := os.MkdirAll(filepath.Join(root, "docs/openapi.json"), 0o755); err != nil {
			t.Fatal(err)
		}

		client.Command("openapi:generate").AssertExitCode(1).
			AssertErrorOutputContains("openapi: writing docs/openapi.json: ")
	})
}

// The document is replaced in one step, so a write that fails leaves the
// one that was there, whole. The directory is read-only here, which stops
// the new file being made beside the old one.
func TestAFailedWriteLeavesTheDocumentThatWasThere(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only directory stops nothing on Windows, or for root")
	}
	client, root := shop(t)
	docs := filepath.Join(root, "docs")
	const previous = "{\"from\": \"the last run\"}\n"
	write(t, filepath.Join(docs, "openapi.json"), previous)
	if err := os.Chmod(docs, 0o555); err != nil {
		t.Fatal(err)
	}
	// The test's directory can't be removed until this one can be written
	// to again.
	t.Cleanup(func() { _ = os.Chmod(docs, 0o755) })

	client.Command("openapi:generate").AssertExitCode(1).
		AssertErrorOutputContains("openapi: writing docs/openapi.json: ")
	if after, _ := os.ReadFile(filepath.Join(docs, "openapi.json")); string(after) != previous {
		t.Errorf("the failed write left the document as:\n%s", after)
	}
}

// Replacing the file keeps what the file was: its mode, and the link that
// the path is when the document is kept somewhere else.
func TestReplacingTheDocumentKeepsItsModeAndItsLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has neither the mode nor, without a privilege, the link")
	}
	client, root := shop(t)
	kept := filepath.Join(root, "storage/api.json")
	write(t, kept, "{}\n")
	if err := os.Chmod(kept, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kept, filepath.Join(root, "docs/openapi.json")); err != nil {
		t.Fatal(err)
	}

	client.Command("openapi:generate").AssertSuccessful()
	written, err := os.ReadFile(kept)
	if err != nil || !strings.Contains(string(written), `"title": "Shop"`) {
		t.Errorf("the file the link points to is %q, with the error %v", written, err)
	}
	if info, err := os.Stat(kept); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode is %v, with the error %v, want 0600", info.Mode().Perm(), err)
	}
	if info, err := os.Lstat(filepath.Join(root, "docs/openapi.json")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the path is no longer a link: %v, with the error %v", info.Mode(), err)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "storage")); len(entries) != 1 {
		t.Errorf("the directory holds %d files, want the document alone", len(entries))
	}
}

// --undocumented is a report on the source: it lists the handlers without
// a summary, and writes no document.
func TestUndocumentedReportsWithoutWriting(t *testing.T) {
	client, root := shopWithOrders(t)

	client.Command("openapi:generate").AssertSuccessful().
		AssertErrorOutputContains("1 of 1 operations have no summary: --undocumented lists their handlers")
	if err := os.Remove(filepath.Join(root, "docs/openapi.json")); err != nil {
		t.Fatal(err)
	}

	report := client.Command("openapi:generate --undocumented").AssertSuccessful().
		AssertErrorOutputContains("1 of 1 operations have no summary:\n").
		AssertErrorOutputContains("listOrders (GET /api/orders)").
		AssertErrorOutputMissing("Wrote ")
	if report.Stdout != "" {
		t.Errorf("the report printed a document:\n%s", report.Stdout)
	}
	if _, err := os.Stat(filepath.Join(root, "docs/openapi.json")); !os.IsNotExist(err) {
		t.Error("the report wrote the document")
	}
}

func TestZeroOptionsGiveTheDefaultTitleAndVersion(t *testing.T) {
	client, root := app(t, openapi.Options{}, nil)
	write(t, filepath.Join(root, "go.mod"), "module shop\n\ngo 1.27\n")

	printed := client.Command("openapi:generate --stdout").AssertSuccessful().Stdout
	for _, want := range []string{`"title": "API"`, `"version": "1.0.0"`} {
		if !strings.Contains(printed, want) {
			t.Errorf("the document doesn't contain %s:\n%s", want, printed)
		}
	}
	page := client.Get("/docs/api").AssertOK()
	if !strings.Contains(page.Body, "<title>API documentation</title>") {
		t.Errorf("the page isn't titled by the default title:\n%s", page.Body)
	}
}
