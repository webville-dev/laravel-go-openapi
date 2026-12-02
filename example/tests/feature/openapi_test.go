package feature_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
	"github.com/pb33f/libopenapi-validator/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/handlers/apitokens"
	"app/models"
	"app/tests"
)

const documentPath = "../../docs/openapi.json"

// api sends requests to the application and checks each exchange against
// the committed OpenAPI document with a real validator.
type api struct {
	t         *testing.T
	client    *laraveltest.Client
	validator validator.Validator
	// answered are the documented responses that a test received, such as
	// "POST /api/posts 201".
	answered map[string]bool
}

func newAPI(t *testing.T, with ...laraveltest.Option) *api {
	t.Helper()

	raw, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatalf("reading the OpenAPI document: %v. Run `go generate ./...`", err)
	}
	document, err := libopenapi.NewDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	// Formats such as date-time are checked, not only read.
	v, errs := validator.NewValidator(document, config.WithFormatAssertions())
	if len(errs) > 0 {
		t.Fatal(errs)
	}

	return &api{t: t, client: tests.New(t, with...), validator: v, answered: map[string]bool{}}
}

// user creates a user who authenticates with the returned API token.
func (a *api) user() (models.User, string) {
	token := a.client.Faker().Alphanumeric(40)
	user := a.client.Create(factories.User, func(user *models.User) {
		user.APIToken = new(apitokens.Hash(token))
	})

	return user, token
}

// request is one request to the API. route is its path in the document,
// such as /api/posts/{post}.
type request struct {
	method, route, path string
	token               string
	body                any
	// upload sends the body as a multipart form with this file.
	upload *webtest.File
}

// http builds the request as the validator reads it.
func (r request) http(t *testing.T) *http.Request {
	t.Helper()

	var body io.Reader
	contentType := ""
	switch {
	case r.upload != nil:
		var buffer bytes.Buffer
		form := multipart.NewWriter(&buffer)
		for name, value := range r.body.(map[string]string) {
			form.WriteField(name, value)
		}
		part, _ := form.CreateFormFile(r.upload.Field, r.upload.Name)
		part.Write(r.upload.Content)
		form.Close()
		body, contentType = &buffer, form.FormDataContentType()
	case r.body != nil:
		encoded, err := json.Marshal(r.body)
		if err != nil {
			t.Fatal(err)
		}
		body, contentType = bytes.NewReader(encoded), "application/json"
	}

	req, err := http.NewRequest(r.method, "http://localhost"+r.path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}

	return req
}

// send sends the request and fails the test unless the response has the
// wanted status and matches the document's schema for that status.
func (a *api) send(r request, status int) *webtest.Response {
	a.t.Helper()

	res := a.client.Do(r.http(a.t))
	if res.Status != status {
		a.t.Fatalf("%s %s: got status %d, want %d: %s", r.method, r.path, res.Status, status, res.Body)
	}

	valid, problems := a.validator.ValidateHttpResponse(r.http(a.t), &http.Response{
		StatusCode: res.Status,
		Header:     res.Header,
		Body:       io.NopCloser(strings.NewReader(res.Body)),
	})
	if !valid {
		a.t.Errorf("%s %s: the %d response doesn't match the document: %s\n%s", r.method, r.path, res.Status, describe(problems), res.Body)
	}
	a.answered[fmt.Sprintf("%s %s %d", r.method, r.route, status)] = true

	return res
}

// accepts reports whether the document says the request is valid.
func (a *api) accepts(r request) (bool, string) {
	valid, problems := a.validator.ValidateHttpRequest(r.http(a.t))

	return valid, describe(problems)
}

func describe[E any](problems []E) string {
	var lines []string
	for _, problem := range problems {
		encoded, _ := json.Marshal(problem)
		lines = append(lines, string(encoded))
	}

	return strings.Join(lines, "\n")
}

// documented returns every response in the document, such as
// "POST /api/posts 201".
func documented(t *testing.T) []string {
	t.Helper()

	raw, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Paths map[string]map[string]struct {
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}

	var all []string
	for path, operations := range document.Paths {
		for method, operation := range operations {
			for status := range operation.Responses {
				all = append(all, fmt.Sprintf("%s %s %s", strings.ToUpper(method), path, status))
			}
		}
	}
	slices.Sort(all)

	return all
}

func TestTheDocumentIsValidOpenAPI(t *testing.T) {
	valid, problems := newAPI(t).validator.ValidateDocument()
	if !valid {
		t.Fatalf("the document isn't valid OpenAPI 3.1:\n%s", describe(problems))
	}
}

func TestTheCommittedDocumentIsUpToDate(t *testing.T) {
	tests.New(t).Command("openapi:generate --check --strict").AssertSuccessful()
}

func TestEveryDocumentedResponseIsWhatTheAPISends(t *testing.T) {
	a := newAPI(t, laraveltest.FakeDisk("public"))
	author, token := a.user()
	_, stranger := a.user()

	published := a.client.CreateMany(17, factories.Post.For("user", author))
	a.client.Create(factories.Post.For("user", author), func(post *models.Post) { post.Status = models.PostArchived })
	draft := a.client.Create(factories.Post.For("user", author).State(factories.Draft))
	post := published[0]
	one := fmt.Sprintf("/api/posts/%d", post.ID)
	missing := "/api/posts/999999999"

	a.send(request{method: "GET", route: "/api/version", path: "/api/version"}, 200)

	// The first page is full, the second is the last, and the third is
	// empty, which between them send every nullable field as both a value
	// and null.
	for _, query := range []string{"", "?page=2", "?page=3", "?status=archived&sort=title", "?search=zzz&sort=oldest"} {
		a.send(request{method: "GET", route: "/api/posts", path: "/api/posts" + query}, 200)
	}

	a.send(request{method: "GET", route: "/api/posts/{post}", path: "/api/posts/" + post.Slug}, 200)
	a.send(request{method: "GET", route: "/api/posts/{post}", path: "/api/posts/" + draft.Slug}, 404)
	a.send(request{method: "GET", route: "/api/posts/{post}", path: "/api/posts/no-such-post"}, 404)

	a.send(request{method: "GET", route: "/api/me", path: "/api/me", token: token}, 200)
	a.send(request{method: "GET", route: "/api/me", path: "/api/me"}, 401)

	valid := map[string]any{"title": "Hello, world", "slug": "hello-world", "status": "published", "tags": []string{"go"}}
	a.send(request{method: "POST", route: "/api/posts", path: "/api/posts", token: token, body: valid}, 201)
	a.send(request{method: "POST", route: "/api/posts", path: "/api/posts", token: token, body: map[string]any{
		"title": "A draft", "slug": "a-draft", "status": "draft", "body": nil,
	}}, 201)
	a.send(request{method: "POST", route: "/api/posts", path: "/api/posts", body: valid}, 401)
	a.send(request{method: "POST", route: "/api/posts", path: "/api/posts", token: token, body: map[string]any{"title": "x"}}, 422)

	change := map[string]any{"title": "A new title", "body": nil, "status": "archived", "tags": []string{"news"}}
	a.send(request{method: "PATCH", route: "/api/posts/{post}", path: one, token: token, body: change}, 200)
	a.send(request{method: "PATCH", route: "/api/posts/{post}", path: one, token: token, body: map[string]any{}}, 200)
	a.send(request{method: "PATCH", route: "/api/posts/{post}", path: one, body: change}, 401)
	a.send(request{method: "PATCH", route: "/api/posts/{post}", path: one, token: stranger, body: change}, 403)
	a.send(request{method: "PATCH", route: "/api/posts/{post}", path: missing, token: token, body: change}, 404)
	a.send(request{method: "PATCH", route: "/api/posts/{post}", path: one, token: token, body: map[string]any{"title": ""}}, 422)

	image := &webtest.File{Field: "image", Name: "cover.png", Content: png}
	cover := one + "/cover"
	a.send(request{method: "POST", route: "/api/posts/{post}/cover", path: cover, token: token, body: map[string]string{"alt": "A sunrise"}, upload: image}, 201)
	a.send(request{method: "POST", route: "/api/posts/{post}/cover", path: cover, token: token, body: map[string]string{}, upload: image}, 201)
	a.send(request{method: "POST", route: "/api/posts/{post}/cover", path: cover, body: map[string]string{}, upload: image}, 401)
	a.send(request{method: "POST", route: "/api/posts/{post}/cover", path: cover, token: stranger, body: map[string]string{}, upload: image}, 403)
	a.send(request{method: "POST", route: "/api/posts/{post}/cover", path: missing + "/cover", token: token, body: map[string]string{}, upload: image}, 404)
	a.send(request{method: "POST", route: "/api/posts/{post}/cover", path: cover, token: token, body: map[string]string{}, upload: &webtest.File{
		Field: "image", Name: "notes.txt", Content: []byte("not an image"),
	}}, 422)

	a.send(request{method: "DELETE", route: "/api/posts/{post}", path: one}, 401)
	a.send(request{method: "DELETE", route: "/api/posts/{post}", path: one, token: stranger}, 403)
	a.send(request{method: "DELETE", route: "/api/posts/{post}", path: missing, token: token}, 404)
	a.send(request{method: "DELETE", route: "/api/posts/{post}", path: one, token: token}, 204)

	// Every response the document promises was received and validated
	// above, so a new route or status can't go untested.
	for _, response := range documented(t) {
		if !a.answered[response] {
			t.Errorf("the document has a response that no request in this test received: %s", response)
		}
	}
}

// The document and the application must agree on which request bodies are
// valid, wherever JSON Schema can say the rule.
func TestTheDocumentAcceptsWhatTheAPIAccepts(t *testing.T) {
	long := strings.Repeat("a", 120)
	body := func(change func(body map[string]any)) map[string]any {
		body := map[string]any{"title": "Hello, world", "slug": "hello-world", "status": "draft"}
		change(body)

		return body
	}

	cases := []struct {
		name  string
		body  map[string]any
		valid bool
	}{
		{"the required fields alone", body(func(map[string]any) {}), true},
		{"every field", body(func(b map[string]any) { b["body"], b["tags"] = "Some text.", []string{"go", "laravel"} }), true},
		{"a null body", body(func(b map[string]any) { b["body"] = nil }), true},
		{"a title at the limit", body(func(b map[string]any) { b["title"] = long }), true},
		{"a title at the limit with spaces around it", body(func(b map[string]any) { b["title"] = "   " + long + "\t\n" }), true},
		{"a title past the limit", body(func(b map[string]any) { b["title"] = long + "a" }), false},
		{"a title too short", body(func(b map[string]any) { b["title"] = "ab" }), false},
		{"a title too short once trimmed", body(func(b map[string]any) { b["title"] = "  ab  " }), false},
		{"a blank title", body(func(b map[string]any) { b["title"] = "   " }), false},
		{"no title", body(func(b map[string]any) { delete(b, "title") }), false},
		{"no slug", body(func(b map[string]any) { delete(b, "slug") }), false},
		{"a slug with capitals", body(func(b map[string]any) { b["slug"] = "Hello-World" }), false},
		{"a slug past the limit", body(func(b map[string]any) { b["slug"] = strings.Repeat("a", 81) }), false},
		{"a status that a new post can't have", body(func(b map[string]any) { b["status"] = "archived" }), false},
		{"a status that doesn't exist", body(func(b map[string]any) { b["status"] = "deleted" }), false},
		{"five tags", body(func(b map[string]any) { b["tags"] = []string{"a", "b", "c", "d", "e"} }), true},
		{"six tags", body(func(b map[string]any) { b["tags"] = []string{"a", "b", "c", "d", "e", "f"} }), false},
		{"a tag twice", body(func(b map[string]any) { b["tags"] = []string{"go", "go"} }), false},
		{"a blank tag", body(func(b map[string]any) { b["tags"] = []string{"go", ""} }), false},
		{"a tag past the limit", body(func(b map[string]any) { b["tags"] = []string{strings.Repeat("a", 31)} }), false},
		{"a title of the wrong type", body(func(b map[string]any) { b["title"] = []int{1} }), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newAPI(t)
			_, token := a.user()
			r := request{method: "POST", route: "/api/posts", path: "/api/posts", token: token, body: tc.body}

			accepted, why := a.accepts(r)
			if accepted != tc.valid {
				t.Errorf("the document accepts the body: %v, want %v\n%s", accepted, tc.valid, why)
			}
			status := 201
			if !tc.valid {
				status = 422
			}
			a.send(r, status)
		})
	}
}

func TestTheDocumentationShowsTheChosenUI(t *testing.T) {
	committed, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, setting string
		script        string
	}{
		{"Scalar by default", "", "https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.86.1"},
		{"Scalar when named", "scalar", "https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.86.1"},
		{"Swagger UI when named", "swagger", "https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/swagger-ui-bundle.js"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{}
			if tc.setting != "" {
				env["OPENAPI_UI"] = tc.setting
			}
			client := tests.New(t, laraveltest.Env(env))

			// Whichever UI is chosen loads the same document, which is the
			// committed one.
			page := client.Get("/docs/api").AssertOK()
			for _, want := range []string{tc.script, `url: "/docs/openapi.json"`} {
				if !strings.Contains(page.Body, want) {
					t.Errorf("the page doesn't contain %s:\n%s", want, page.Body)
				}
			}
			res := client.Get("/docs/openapi.json").AssertOK().AssertHeader("Content-Type", "application/json")
			if res.Body != string(committed) {
				t.Error("/docs/openapi.json doesn't serve the committed document")
			}
		})
	}
}

// png is a one-pixel PNG image.
var png = func() []byte {
	raw, _ := url.PathUnescape("%89PNG%0D%0A%1A%0A%00%00%00%0DIHDR%00%00%00%01%00%00%00%01%08%06%00%00%00%1F%15%C4%89%00%00%00%0DIDATx%9Cc%F8%CF%C0%F0%1F%00%05%00%01%FF%89%99%3D%1D%00%00%00%00IEND%AEB%60%82")

	return []byte(raw)
}()
