package generator

import (
	"os"
	"path/filepath"
	"testing"
)

// Fixture returns the absolute path of the fixture application
// testdata/name, and skips the test when it isn't there. Each fixture is a
// module of its own, so the module zip that the go command downloads leaves
// it out, while the golden files ship: the tests that read a fixture run
// only in a checkout of the repository. In CI, a missing fixture fails.
func Fixture(t testing.TB, name string) string {
	t.Helper()

	dir, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("the fixture application testdata/%s is missing: %v", name, err)
		}
		t.Skipf("the fixture application testdata/%s isn't here, as in a downloaded module: run the tests in a checkout of the repository", name)
	}

	return dir
}
