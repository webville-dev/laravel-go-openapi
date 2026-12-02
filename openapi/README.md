# OpenAPI for Laravel Go

Generates an OpenAPI 3.1 document from a Laravel Go application's own code:
its route table, handlers, form structs, `Rules()` methods, and response
types. There are no annotations and no YAML to maintain, and handlers stay
`func(*web.Request) *web.Response`.

The package adds:

- the `openapi:generate` command, which writes `docs/openapi.json`;
- `GET /docs/api`, which shows the document in Scalar or Swagger UI;
- `GET /docs/openapi.json`, which serves the document, embedded in the binary.

## Install

```sh
go get github.com/example/laravel-openapi
```

This module isn't published. Until it is, point at a checkout:

```
// go.mod
require github.com/example/laravel-openapi v0.0.0
replace github.com/example/laravel-openapi => ../openapi
```

Embed the generated document, in `docs/docs.go`:

```go
// Package docs holds the API's generated OpenAPI document.
package docs

import "embed"

// The pattern is *, not openapi.json, so the application still compiles
// before the document is first generated.
//
//go:embed *
var Files embed.FS
```

List the package in `bootstrap/app.go`:

```go
Packages: []laravel.Package{
	openapi.New(openapi.Options{
		Title:   "Example API",
		Version: "1.0.0",
		Spec:    docs.Files,
	}),
},
```

Add a `go:generate` line to `main.go`:

```go
//go:generate go run . openapi:generate
```

That is all the wiring there is. The package finds the routes itself (see
[How it works](#how-it-works)).

## Use

```sh
go generate ./...                            # write docs/openapi.json
go run . openapi:generate --check --strict   # CI: fail if it is stale
go run . serve                               # then open /docs/api
```

Commit `docs/openapi.json`. The same source and options always give the
same bytes: the document never reads the environment.

| Flag | Effect |
| --- | --- |
| `--output path` | Write to `path` instead of `Options.Output` |
| `--stdout` | Print the document instead of writing it |
| `--check` | Write nothing; exit 1 and show the first difference if the file is out of date or missing |
| `--strict` | Exit 1 if anything in the API couldn't be read (see [Warnings](#warnings)) |

The command needs the Go toolchain and the application's source, so run it
in development and CI, not from a deployed binary. The deployed binary
serves the embedded file.

A drift test keeps the check in `go test` too:

```go
func TestTheCommittedDocumentIsUpToDate(t *testing.T) {
	tests.New(t).Command("openapi:generate --check --strict").AssertSuccessful()
}
```

## Options

| Option | Default | Environment | |
| --- | --- | --- | --- |
| `Title`, `Version`, `Description` | `API`, `1.0.0`, none | | The document's `info` |
| `Servers` | none | | Base URLs, such as `https://api.example.com` |
| `Output` | `docs/openapi.json` | | Where the command writes |
| `Spec` | none | | The `embed.FS` holding the document. Without it, the route reads `Output` from disk |
| `UI` | `openapi.Scalar` | `OPENAPI_UI` | The page at `Path`: `openapi.Scalar` or `openapi.SwaggerUI` |
| `Path` | `/docs/api` | `OPENAPI_DOCS_PATH` | Where the UI is served |
| `SpecPath` | `/docs/openapi.json` | `OPENAPI_SPEC_PATH` | Where the document is served |
| `Middleware` | none | | Runs before both routes, such as to admit only staff |
| `Disabled` | `false` | `OPENAPI_DOCS=false` | Leaves both routes out and keeps the command |
| `Include` | the API group's routes | | Reports whether a route is documented |
| `ExactLengths` | `false` | | See [Trimmed lengths](#trimmed-lengths) |
| `SessionCookie` | `laravel_session` | | The cookie named by the session security scheme |

A variable, when set, overrides its option.

### Choosing the UI

```go
openapi.New(openapi.Options{UI: openapi.SwaggerUI})
```

```sh
OPENAPI_UI=swagger   # or scalar; overrides Options.UI
```

Both UIs load the same document from `SpecPath`. Each is loaded from
jsDelivr at an exact version, `@scalar/api-reference@1.86.1` and
`swagger-ui-dist@5.36.0`, set in `docs.go`; nothing follows `latest`. Any
other value stops the application starting, with an error that names the
two choices.

## What is read from the code

### Requests

| Code | Document |
| --- | --- |
| `r.Validate[T]()`, `r.ValidateInto(&x)`, `r.Bind[T]()`, `r.BindInto(&x)` | `requestBody` with T's schema, as `application/json` |
| A form with a `*web.Upload` or `[]*web.Upload` field | `multipart/form-data`, the field as `format: binary` |
| `r.Query[T]()`, `r.QueryInto(&x)` | One query parameter per field; slices as `name[]`; defaults from the struct literal passed in |
| `r.Page(n)`, `r.PageNamed(...)` | A `page` query parameter, or `cursor` when the handler returns a cursor paginator |
| `r.PathInt("id")` | An integer path parameter |
| `model.FromRoute[M](r, "post")`, `{post:slug}`, `RouteKeyName()` | A path parameter with the bound column's type, and a 404 |

### Rules

Read from the AST of the form's `Rules()` method.

| Rule | Schema |
| --- | --- |
| `Required` | `required`; and `minLength: 1`, as a blank string fails it |
| `Min`, `Max`, `Between`, `Size` | By the field's type: length for strings, `minimum`/`maximum` for numbers, `minItems`/`maxItems` for slices |
| `In`, `NotIn` | `enum`, `not: {enum}`. Typed constants are followed to their values |
| `Email`, `URL`, `UUID` | `format` |
| `Regex` | `pattern` |
| `MultipleOf` | `multipleOf` |
| `Each(...)` | `items`; `Distinct` is `uniqueItems` |
| `validation.Sometimes[T]` | Never required |
| Pointer field | `type: [T, "null"]` |
| `Unique`, `Exists`, `rule.Func`, `When`, custom rules, and anything else | Listed by name in `x-rules`, so the reader still sees them |

### Responses and errors

| Code | Document |
| --- | --- |
| `web.JSON(v)` | 200 with v's schema |
| `web.Created(v)`, `web.NoContent()` | 201, 204 |
| `.WithStatus(code)` | That status |
| `web.Text`, `web.HTML`, `web.Redirect`, `web.File` | Their content types and statuses |
| A helper of the application that returns `*web.Response` or takes `*web.Request` | Followed, up to eight calls deep |
| `web.Abort(code)`, `web.Abortf`, `auth.Authorize` | That status, 403 for `Authorize`, with the error schema |
| Validating a body | 422 with the validation error schema |
| Reading the query | 400 |
| Route model binding | 404 |
| `auth.Via(...)` middleware | 401 and a `bearerAuth` security scheme |
| `auth.Authenticate` middleware | 401 and a session cookie security scheme |

Error bodies are the ones Laravel Go sends: `{"message": "..."}`, and for
validation `{"message": "...", "errors": {"field": ["..."]}}`.

### Types

| Go | Schema |
| --- | --- |
| Struct | A named component, with fields by their `json` tags; embedded structs flattened |
| `time.Time` | `string`, `format: date-time` |
| `date.Date` | `string`, `format: date` |
| `numeric.Decimal` | `string`, `format: decimal` |
| A named type with constants | `enum`, as a component of its own |
| `db.JSON[T]` | T's schema |
| `*db.Paginator[T]`, `SimplePaginator`, `CursorPaginator` | The shape their `MarshalJSON` writes (`data`, `current_page`, `next_page_url`, `per_page`, and so on), as a component such as `PostPaginator` |
| Doc comments | An operation's summary and description; a schema's, property's, and package's (tag's) description. `Deprecated:` marks the operation deprecated |

Operations are named after the route's name, or else its handler, and
tagged by the handler's package.

## Trimmed lengths

Laravel trims strings before it validates them, so `Max(120)` accepts 120
characters with spaces around them. A plain `maxLength: 120` would reject
input that the application accepts. A string's length limits are therefore
written as a `pattern` that measures the trimmed text, with the limit
stated in the description:

```json
"title": {
  "description": "Must be 3 to 120 characters, not counting surrounding whitespace.",
  "type": "string",
  "pattern": "^[\\s\\x85\\xA0]*[^\\s\\x85\\xA0][\\s\\S]{1,118}[^\\s\\x85\\xA0][\\s\\x85\\xA0]*$"
}
```

Fields that Laravel doesn't trim (`password`, `password_confirmation`,
`current_password`) get plain `minLength` and `maxLength`. A limit over
1000 characters is more than a pattern can count and goes to `x-rules`. If
the application removed the `TrimStrings` middleware, set
`ExactLengths: true` for plain `minLength` and `maxLength` everywhere.

`enum`, `format`, and `Regex` patterns are checked against the value as
sent, so a client that pads an email address with spaces is accepted by the
application and rejected by the document.

## Warnings

Whatever can't be read is left out or left loose, and reported with its
route and position:

```
routes/api.go:10: GET /api/ping: the handler is a closure, which the route table can't name: declare it as a function to document its request and responses
models/models.go:50: GET /api/tickets: map[string]any holds values of any type: its schema is an object with any properties. Use a struct to document them
handlers/tickets/forms.go:156: PUT /api/tickets/{ticket}/name: the rules of Name are a list built when the request arrives, so they can't be read
```

The command prints warnings and still writes the document. With `--strict`
it exits 1 instead, which keeps an undocumented route out of the main
branch.

## Not supported

- **Closure handlers.** The route is listed with its path and method only.
- **Rules built at run time**: a `[]validation.Rule` assembled in a loop, a
  rule held in a variable, a limit that isn't a constant.
- **`any`, `map[string]any`, and types with a custom `MarshalJSON`**: an
  open schema, with a warning.
- **Conditional rules.** `When(...)` is named in `x-rules`; the schema
  doesn't change with the condition.
- **Statuses that aren't constants**, and responses chosen through an
  interface or a function value.
- **Responses written by middleware** other than the two auth middlewares
  (rate limiting's 429, for example).
- **Routes that answer every method** (`route.Any`), which OpenAPI can't
  express.
- **Response headers, examples, and webhooks.**
- **The web group's routes.** Only JSON routes are documented by default;
  `Include` can widen that.
- **More than one application per `Package` value.** Call `openapi.New`
  once per application, as `bootstrap.Options()` does.
- **Offline documentation pages.** The UIs load from a CDN.

A `Bind` that skips validation is still documented with the form's rules,
since the form declares them.

## How it works

`Register` adds a bare route group. Every router in a Laravel Go
application shares one route table, so the `*routing.Router` passed to that
group can list every route, the application's included, through
`Router.Routes()`. The package keeps the router and reads the table when
the command runs, after all routes are registered. Nothing in the
application passes routes to the package.

The command then loads the application's packages with `go/packages`
(syntax and types for the application, export data for its dependencies,
about half a second), finds each route's handler by the name in the route
table, and walks its body with `go/ast` and `go/types`.

## Develop

```sh
go test ./...                               # unit and golden tests
go test ./internal/generator -update        # rewrite the golden files
```

`internal/generator/testdata/app` is a fixture application; its document
and warnings are in `testdata/openapi.golden.json` and
`testdata/warnings.golden.txt`.
