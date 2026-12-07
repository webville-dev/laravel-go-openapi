package generator

import (
	"strings"
	"testing"

	"go.laravel.com/web"
)

// A panic while a route is read is a bug in the generator. It comes back
// as an error that names the route and has the stack, and not as a panic
// in the caller. The closureStep pattern is nil here to cause one: nothing
// in the package is there for a test to break.
func TestAPanicInTheGeneratorIsAnErrorThatNamesTheRoute(t *testing.T) {
	pattern := closureStep
	closureStep = nil
	t.Cleanup(func() { closureStep = pattern })

	result, err := Generate(Config{Dir: Fixture(t, "app")}, []web.Route{
		{URI: "/api/ping", Methods: []string{"GET", "HEAD"}, Handler: "fixture/routes.API.func1", JSON: true},
	})
	if err == nil || result != nil {
		t.Fatalf("the result is %v and the error is %v, want no result and an error", result, err)
	}
	for _, want := range []string{
		"openapi: the generator panicked while it read GET /api/ping, which is a bug in laravel-go-openapi",
		"nil pointer dereference",
		// The stack says where, down to the function that panicked.
		"generator.(*generator).handler(",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error doesn't say %q:\n%v", want, err)
		}
	}
}

// Include is the caller's function, so its panic is the caller's to see:
// as an error it would be reported as the generator's bug.
func TestAPanicInIncludeIsNotCaught(t *testing.T) {
	dir := Fixture(t, "app")
	defer func() {
		if cause := recover(); cause != "the application's own" {
			t.Errorf("Generate recovered the panic, or panicked with %v", cause)
		}
	}()

	_, err := Generate(Config{Dir: dir, Include: func(web.Route) bool { panic("the application's own") }}, []web.Route{{URI: "/api/health"}})
	t.Errorf("Generate returned %v, want the panic", err)
}
