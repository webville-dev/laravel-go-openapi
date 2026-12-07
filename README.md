# OpenAPI for Laravel Go

Generates an OpenAPI 3.1 document from a Laravel Go application's own code:
its route table, handlers, form structs, `Rules()` methods, and response
types. There is no YAML to maintain, and handlers stay
`func(*web.Request) *web.Response`. Where the code can't say something, a
[`//openapi:` directive](#directives) in a doc comment does.

The package adds:

- the `openapi:generate` command, which writes `docs/openapi.json`;
- `GET /docs/api`, which shows the document in Scalar or Swagger UI;
- `GET /docs/openapi.json`, which serves the document, embedded in the binary;
- `GET /docs/api/assets/{file}`, which serves the page's script, and the UI
  itself when the application [holds it](#offline-pages).

## Install

```sh
go get github.com/webville-dev/laravel-go-openapi
```

It needs Go 1.27 and `go.laravel.com` v0.2.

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

List the package in `bootstrap/app.go`. The package is named `openapi`,
which the import path doesn't end in, so name the import:

```go
import openapi "github.com/webville-dev/laravel-go-openapi"
```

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

`openapi:generate` needs write access to the directory of the output file,
and not only to the file: it replaces the file in one step, by renaming a
new one over it, so that the document's route never serves half of one.

| Flag | Effect |
| --- | --- |
| `--output path` | Write to `path` instead of `Options.Output` |
| `--stdout` | Print the document instead of writing it |
| `--check` | Write nothing; exit 1 and show the first difference if the file is out of date or missing |
| `--strict` | Exit 1 if anything in the API couldn't be read, or a directive is wrong (see [Warnings](#warnings)) |
| `--undocumented` | List the handlers that have no summary, and write nothing (see [Summaries](#summaries)) |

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

| Option | Default | |
| --- | --- | --- |
| `Title`, `Version`, `Description` | `API`, `1.0.0`, none | The document's `info` |
| `Servers` | none | Base URLs, such as `https://api.example.com` |
| `Output` | `docs/openapi.json` | Where the command writes |
| `Spec` | none | The `embed.FS` holding the document. Without it, the route reads `Output` from disk |
| `UI` | `openapi.Scalar` | The page at `Path`: `openapi.Scalar` or `openapi.SwaggerUI` |
| `UIAssets` | none | The UI's files, for the application to serve itself. See [Offline pages](#offline-pages) |
| `Path` | `/docs/api` | Where the UI is served. Its files are at `Path` + `/assets` |
| `SpecPath` | `/docs/openapi.json` | Where the document is served |
| `Middleware` | none | Runs before the three routes, such as to admit only staff |
| `Disabled` | `false` | Leaves the three routes out and keeps the command. `OPENAPI_DOCS=false` does the same, such as in production |
| `Include` | the API group's routes | Reports whether a route is documented |
| `ExactLengths` | `false` | See [Trimmed lengths](#trimmed-lengths) |
| `SessionCookie` | `laravel_session` | The cookie named by the session security scheme |
| `RequireSummaries` | `false` | Makes each handler without a summary a warning (see [Summaries](#summaries)) |
| `Tags` | none | The order and descriptions of the groups (see [Tags](#tags)) |

### Choosing the UI

```go
openapi.New(openapi.Options{UI: openapi.SwaggerUI})
```

Both UIs load the same document from `SpecPath`. Each is loaded from
jsDelivr at an exact version, `@scalar/api-reference@1.86.1` and
`swagger-ui-dist@5.36.0`, set in `docs.go`; nothing follows `latest`. Any
other value stops the application starting, with an error that names the
two choices.

Swagger UI's validator is off, so the document's URL isn't sent to
`validator.swagger.io`. Requests sent from either UI's "try it" go straight
from the browser to the API.

### Offline pages

The page needs the browser to reach jsDelivr unless the application serves
the UI itself. Two packages of this module hold the UIs; give `UIAssets`
the one for the UI you chose:

```go
import "github.com/webville-dev/laravel-go-openapi/scalarui"

openapi.New(openapi.Options{UIAssets: scalarui.Files})
```

```go
import "github.com/webville-dev/laravel-go-openapi/swaggerui"

openapi.New(openapi.Options{UI: openapi.SwaggerUI, UIAssets: swaggerui.Files})
```

The page then loads every file from `Path` + `/assets`, such as
`/docs/api/assets/standalone.js`, behind `Middleware`, and the browser
makes no request to any other host. The files are the same versions the
CDN pages load.

| | In the binary, gzipped | Licence |
| --- | --- | --- |
| `scalarui` | about 1.4 MB | MIT |
| `swaggerui` | about 0.5 MB | Apache-2.0 |

The binary grows only when the application imports one of the two
packages. Both are part of this module, so `go get` downloads about 2 MB
more for every application, whether it uses them or not. Each UI's licence
and notices are embedded beside it and served from the same path, such as
`/docs/api/assets/LICENSE`.

The files are stored gzipped and sent that way to a browser that accepts
gzip, and unzipped to one that doesn't. Each URL on the page carries the
file's hash, and is cached for a year; a new version of the package has
new URLs.

`UIAssets` is any `fs.FS`, so an application can serve a build of its own:
Scalar's page loads `standalone.js`, and Swagger UI's
`swagger-ui-bundle.js` and `swagger-ui.css`, from the root of the file
system, each stored under that name or gzipped as that name with `.gz`.
The route serves every regular file in the root and nothing below it. A
`UIAssets` without a file the chosen UI loads, such as `scalarui.Files`
with `openapi.SwaggerUI`, stops the application starting, with an error
that names the file.

On `localhost` and other development hosts, such as a `.test` domain,
Scalar shows a toolbar for developers (Share, Generate SDK, Ask AI). Its
buttons call Scalar's services when they are pressed; nothing is sent
until then, and the toolbar isn't shown on a public host.

### Content-Security-Policy

The pages have no inline script or style: the UI is started by a small
script served from `Path` + `/assets/init.js`. When the request's context
has a nonce, as Laravel's `vite.WithCSPNonce` sets it, every `<script>` and
`<link>` on the page carries it, so a middleware in `Middleware` can send
a policy for the page:

```go
csp := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
	nonce := rand.Text()
	res := next(r.WithContext(vite.WithCSPNonce(r.Context(), nonce)))

	return res.WithHeader("Content-Security-Policy",
		"default-src 'none'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self'; "+
			"connect-src 'self'; img-src 'self' data:")
})
```

That policy is enough for Swagger UI with `UIAssets` set. Scalar needs
`style-src 'self' 'unsafe-inline'` instead, without a nonce in `style-src`:
it reads the nonce for its main stylesheet from a `<meta>` tag that the
page has, and then adds other styles that carry none. Its scripts need no
`'unsafe-inline'` or `'unsafe-eval'`. Without `UIAssets`, add
`https://cdn.jsdelivr.net` to `script-src` and `style-src`. `connect-src`
lists where the document is and where "try it" may send requests: add the
API's origin when it isn't the page's.

## What is read from the code

### Requests

| Code | Document |
| --- | --- |
| `r.Validate[T]()`, `r.ValidateInto(&x)` | `requestBody` with T's schema and its [rules](#rules), as `application/json` |
| `r.ValidateInto(&x, rule.Field(&x.Name, ...))`, `r.ValidateInInto(bag, &x, ...)`, `r.QueryInto(&x, ...)` | The request body, or the query parameters, by the [rules the handler passes](#rules-the-handler-passes) and not by x's own `Rules()` |
| `r.Bind[T]()`, `r.BindInto(&x)` | `requestBody` with T's schema and none of its rules: Bind checks only that each value fits its field, so nothing is required. The 422 stays, for a value that doesn't fit |
| A form with a `*web.Upload` or `[]*web.Upload` field | `multipart/form-data`, the field as `format: binary` |
| `r.Query[T]()`, `r.QueryInto(&x)` | One query parameter per field; slices as `name[]`; defaults from the struct literal passed in. See [Query parameters](#query-parameters) |
| `auth.VerifyEmail(r)`, the `middleware.ValidateSignature` middleware | A required `signature` and an optional `expires` query parameter, and the 401 and 403 of a link that isn't valid |
| `r.Page(n)`, `r.PageNamed(...)` | A `page` query parameter, or `cursor` when the handler returns a cursor paginator |
| `r.PathInt("id")` | An integer path parameter, and a 404 |
| `strconv.Atoi(r.PathValue("id"))`, `strconv.ParseInt(..., 10, bits)`, `strconv.ParseUint(..., 10, bits)` | An integer path parameter of that size, also when a variable holds the text. Base 10 only. What a value that isn't a number answers is the handler's to say |
| `model.FromRoute[M](r, "post")`, `{post:slug}`, `RouteKeyName()` | A path parameter with the bound column's type, and a 404 |

### Rules

Read from the AST of the form's `Rules()` method, or of the
[rules a handler passes](#rules-the-handler-passes) in its place.

| Rule | Schema |
| --- | --- |
| `Required` | `required`; and `minLength: 1`, as a blank string fails it |
| `Present` | `required`, and nothing more: the field may be empty or null |
| `Filled` | `minLength: 1`, `minItems: 1`, or `minProperties: 1` for a map, and never null; the field may still be left out |
| `Accepted`, `Declined` | `required`, and `enum: [true]` or `[false]` for a bool, or the words Laravel takes (`yes`, `on`, `1`, `true`) for a string |
| `Min`, `Max`, `Between`, `Size` | By the field's type: length for strings, `minimum`/`maximum` for numbers, `minItems`/`maxItems` for slices |
| `In`, `NotIn` | `enum`, `not: {enum}`. Typed constants are followed to their values, and so is a list that never changes: a package-level or local slice or array of constants that nothing assigns to, appends to, or takes the address of. A plain field whose `In` lists every constant of a type, such as a `string` with `In(PlanFree, PlanPro, PlanEnterprise)`, is a `$ref` to that type's component, as a field of the type is; values that only equal a type's, such as `In("free", "pro", "enterprise")`, and a part of a type's values stay the field's own `enum` |
| `Email`, `URL`, `UUID`, `IPv4`, `IPv6`, `Date`, `DateTime` | `format` |
| `Base64` | `contentEncoding: base64` |
| `Regex` | `pattern`, translated (see [Patterns](#patterns)) |
| `Alpha`, `AlphaNum`, `AlphaDash`, `ASCII`, `ULID`, `HexColor` | `pattern`: Laravel's own, translated. The first three take any language's letters, marks, and digits, as `\p{L}`, `\p{M}`, and `\p{N}` |
| `Digits`, `DigitsBetween`, `MinDigits`, `MaxDigits` | `pattern`, such as `^[0-9]{4}$`, on a string |
| `StartsWith`, `EndsWith` | `pattern`, such as `^SN-` or `\.txt$` |
| `RequiredKeys`, `AllowedKeys` | `required` and `propertyNames`, on a map |
| `MultipleOf` | `multipleOf` |
| `Each(...)` | `items`; `Distinct` is `uniqueItems` |
| `Confirmed` | A `<field>_confirmation` property beside the field, of the field's type and format, unless the form declares one. It is required when the field is; for an optional field its description says when it is read. That the two must match stays in `x-rules` |
| `validation.Sometimes[T]` | Never required |
| Pointer field | `type: [T, "null"]` |
| `Unique`, `Exists`, `rule.Func`, `When`, custom rules, and anything else | Listed by name in `x-rules`, so the reader still sees them |

A field has one `pattern`. A `Regex` of the field's own comes first, then
the first named rule that is a pattern; any after that are listed in
`x-rules`, and so is a rule about text on a field that isn't text, such as
`Digits` on an `int`. These stay in `x-rules` because no keyword says them
exactly: `IP` (either kind of address), `MACAddress` (whatever Go's
`net.ParseMAC` reads), `Lowercase`, `Uppercase`, `NotRegex`,
`DoesntStartWith`, `DoesntEndWith`, `Mimes`, `Extensions`, `Image`, and the
rules that compare one field with another.

### Rules the handler passes

`ValidateInto`, `ValidateInInto`, and `QueryInto` take `rule.Field(...)`
arguments, which Laravel runs in place of the `Rules()` method of the
struct they read into. The generator reads them the same way, where they
are written in the call:

```go
var form struct {
	Name  string `json:"name"`
	Seats int    `json:"seats"`
}
err := r.ValidateInto(&form,
	rule.Field(&form.Name, rule.Required, rule.Max(120)),
	rule.Field(&form.Seats, rule.Min(1)),
)
```

- The struct's own `Rules()` isn't documented for that call: a field the
  handler passes no rules for has none. A struct it embeds, and a struct
  one of its fields holds, keep their own `Rules()`, as they do in Laravel.
- A named struct's body is a [component of its own](#component-names),
  named for the function, as `SquadRename`: `#/components/schemas/Squad`
  stays the `Squad` that its own `Rules()` describes, for a handler that
  calls `r.Validate[Squad]()`. An unnamed struct's is written out in the
  operation.
- A list that is spread into the call, as `r.ValidateInto(&form,
  fields...)`, is built when the request arrives, and an empty one leaves
  the struct's own `Rules()` in force. Neither is documented: the fields
  have their types and no rules, with a warning. A single field's rules
  held in a variable are a warning too, and the other fields are read.

### Responses and errors

| Code | Document |
| --- | --- |
| `web.JSON(v)` | 200 with v's schema. A map written out in the handler with constant keys, such as `map[string]string{"message": "Sent."}` or `map[string]any{"data": posts}`, is an object with those properties, all required |
| `web.Created(v)`, `web.NoContent()` | 201, 204 |
| `.WithStatus(code)` | That status |
| `.WithHeader(name, value)` | That header, on the response's status (see [Response headers](#response-headers)) |
| `web.Text`, `web.HTML`, `web.Redirect` | Their content types and statuses |
| `web.File`, `web.Download`, `web.DiskFile`, `web.DiskDownload` | 200 with a binary body, and the 404 of a file that isn't there. The content type is that of a constant file name's extension, else `application/octet-stream`: client generators read that as bytes of any kind, and some drop a `*/*` response |
| `web.Attachment`, `web.StreamDownload` | 200 with a binary body, typed the same way |
| `web.Stream` | 200 with the content type that `WithHeader("Content-Type", ...)` sets, else `text/plain` |
| `web.StreamJSON` | 200 with an array of the items' type |
| `web.Events`, `web.StreamEvents` | 200 as `text/event-stream` |
| A helper of the application that returns `*web.Response` or takes `*web.Request` | Followed, up to eight calls deep, with the arguments it is called with (see below) |
| `web.Abort(code)`, `web.Abortf`, `web.Errorf`, `web.Error{Status: code}` | That status, with the error schema. A constant message describes the response, with each formatted value as `…` |
| `auth.Authorize`, `auth.AuthorizeFor` | 403, and whatever the policy returns where that error reaches `web.Fail`: `DenyAsNotFound` is 404, `DenyWithStatus(code)` and `&auth.Denial{Status: code}` that status, `Deny` and `Allow` 403. A denial passed straight to `web.Fail` is documented the same way |
| `auth.Can`, `auth.Allows`, `auth.Ability.Allowed`, `auth.GuestAbility.Allowed` | No 403: denials become `false`, so the error carries only the policy's other errors (such as the 404 of a row it looks up), where that error reaches `web.Fail` |
| `First`, `Sole`, `Find`, `FindMorph`, `auth.Found` | 404, where the error reaches the response (see below) |
| Validating a body | 422 with the validation error schema |
| Reading the query | 400, when a parameter is required |
| Route model binding | 404 |

Error bodies are the ones Laravel Go sends: `{"message": "..."}`, and for
validation `{"message": "...", "errors": {"field": ["..."]}}`.

A response with several causes, such as a 403 from both a policy and
`RequireVerifiedEmail`, lists them in its description.

**A status with several shapes lists them all.** A handler that answers
200 with a `Summary` on one path and a `Detail` on another documents both.
They are written as `oneOf` only when no response could match two of them:
shapes of different JSON types, or structs that each require a property
the other never has. Otherwise they are `anyOf`, since `oneOf` fails a
value that matches twice: a `Detail` with every property a `Summary`
requires, two lists (an empty one is both), or a map of any keys.

**Only statements that can run are read.** A handler's body, and each
helper's, is walked in order. A condition that is a constant, such as a
helper's `if created` when it is called with `true`, chooses its branch, and
nothing after a `return` is read. So a helper that answers 200 or 201 by an
argument documents the one status each caller asks for.

**A missing row is a 404 only where it fails the request.** `First`, `Sole`,
and `Find` return `*db.NotFoundError`, which Laravel renders as 404 when it
reaches `web.Fail`. The generator follows each error value from the call
that made it: through assignments, `fmt.Errorf("...: %w", err)`,
`errors.Join`, a helper's return, and the callback of `db.Transaction`. The
404 is dropped on a path where the code has handled the miss, by
`db.IsNotFound(err)`, `errors.Is(err, sql.ErrNoRows)`, or `errors.As` for
`*db.NotFoundError`. An error that `fmt.Errorf` writes with `%v` or `%s`
is text in the new one and not wrapped by it, so it carries no 404; only
the operand of a `%w` does. Denials (`auth.Deny`, `auth.Allow`,
`auth.DenyAsNotFound`, `auth.DenyWithStatus`, and `&auth.Denial{Status: code}`)
are followed the same way, and documented only where their error reaches
`web.Fail`: `auth.Can`, `auth.Allows`, and `Allowed` drop them, while
`db.IsNotFound` drops only a missing row's 404.

### Response headers

| Code | Document |
| --- | --- |
| `.WithHeader(name, value)` chained onto the call that builds the response: `web.JSON(v)`, `web.NoContent()`, `web.Abort(code)`, a helper of the application | The header on that response's status, as a string |
| `res.WithHeader(...)`, `res.Header.Set(...)`, `res.Header.Add(...)` on a response held in a variable | The same, and never required |
| `web.Fail(err).WithHeader(...)` | The header on each status the error is known to answer with, such as the 404 of a missing row |
| `&web.Error{Status: code, Header: http.Header{"Retry-After": {"120"}}}` | The headers on that status |
| `web.Redirect`, `web.RedirectRoute`, `web.Back` | `Location`, a `uri-reference`: Laravel sends a path such as `/login` as it was given |
| `web.Download`, `web.DiskFile`, `web.DiskDownload`, `web.Attachment`, `web.StreamDownload` | `Content-Disposition` on the 200, and not on the 404 of a file that isn't there. `web.File` sets none |
| `middleware.Throttle`, and a middleware of the application | See [Middleware](#middleware) |

```go
return web.JSON(ticket).WithStatus(http.StatusAccepted).WithHeader("X-Queue", "default")
```

```json
"202": {
  "description": "Accepted",
  "headers": {
    "X-Queue": { "required": true, "schema": { "type": "string", "examples": ["default"] } }
  },
  "content": { … }
}
```

**A header is `required` only where the code proves it.** Every way the
operation answers the status has to set the header for sure: Laravel sets
it, or `WithHeader` is chained onto the call that builds the response with
no variable in between. A header that a statement sets on a variable is
documented without `required`, because the generator doesn't follow which
statements run. So is a header that only one of two responses of the
status has, and one that a directive declares.

**A value is an example, and the type is a string.** A constant value is
listed in the schema's `examples`, sorted, and never as a `const` or an
`enum`: another statement may set another value. A header the application
sets is a string whatever its value looks like, since a `Retry-After` may
be a number of seconds or a date. `//openapi:header` gives it a type. The
headers Laravel sets itself have the types Laravel gives them.

**A name is matched without regard to case.** `x-queue` and `X-Queue` are
one header, written as the code spells it. Laravel's own are written as
its documentation spells them, such as `X-RateLimit-Limit`, which Go
sends as `X-Ratelimit-Limit`.

**These are left out:** `Content-Type`, which is the response's media
type; cookies, set by `WithCookie`, `WithoutCookie`, or a `Set-Cookie`
header; and what Laravel adds to every response or for its own purposes,
such as `X-Request-Id`, `Content-Length`, and the headers of
`SecurityHeaders`, `CacheHeaders`, and CORS. A `Cache-Control` or `ETag`
that the application sets with `WithHeader` is documented like any other.

A header that can't be read is a warning that names `//openapi:header`:
one whose name isn't a constant, one set on a response the generator
can't follow back to the call that builds it (after
`res = res.WithHeader(...)`, or in a helper that is handed the response),
one on a response whose status isn't a constant or on an error whose
status isn't known, and the `Header` of a `web.Error` that isn't written
out as a literal. A header never adds a response: it is documented on a
status the operation is known to answer with.

### Middleware

| Middleware | Document |
| --- | --- |
| `auth.Via(...)` | 401 and a `bearerAuth` security scheme |
| `auth.Authenticate` | 401 and a session cookie security scheme |
| `auth.RequireVerifiedEmail` | 401 and 403 |
| `middleware.ValidateSignature` | 403, and the `signature` and `expires` parameters |
| `middleware.Throttle` | 429 with `Retry-After`, `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset`. Every response it passes on has `X-RateLimit-Limit` and `X-RateLimit-Remaining` |
| A middleware of the application: a type with a `Handle` method, a function, or a closure | The errors its body answers with, read as a handler's is. What it passes on from `next` is the handler's, with the headers it sets on it: `next(r).WithHeader(...)`, or `res := next(r)` and then `res.Header.Set(...)` |

A closure middleware, inline or returned by a factory, is read when the
generator can tell which function literal the route table means (see
[Not supported](#not-supported)). `//openapi:response` on a middleware
documents what it answers on every route behind it, and
`//openapi:header` the headers it sets. A middleware type takes them on
the type, not on its `Handle` method, where they are a warning. A
middleware factory (a function returning a middleware type whose body
contains a middleware literal) takes them on its doc comment; an inline
closure takes none.

**A middleware's header is on the responses it passes on, and not on its
own.** Those are the responses of the handler and of the middleware after
it in the route's list, their errors included. A 403 that the middleware
answers itself doesn't have the header, and neither does the 401 of a
middleware before it. A status that both the middleware and the handler
answer has the header without `required`.

### Query parameters

A query parameter that fails its rules isn't an error unless it is
required: Laravel drops it and carries on. The schema still says what a
value must be to count, the description ends with "Ignored when it isn't
valid.", and the parameter is marked `x-lenient: true`, so a contract test
can tell a rule from a filter.

A pointer field, such as `*int64`, makes its parameter optional, not
nullable: a query string can't send null, so the schema doesn't allow it.

### Patterns

`rule.Regex` takes Go's RE2 syntax, and `pattern` is ECMA-262, which many
readers compile with the `u` flag. The generator parses each pattern and
writes it again in the syntax both accept: groups, named or not, as
`(?:...)`, `\z` as `$`, flags such as `(?i)` and `(?s)` folded into the classes,
POSIX classes as ranges, `\pL` as `\p{L}`, and no escape that the `u` flag
refuses. The package's tests compile every pattern in Node with the `u`
flag and check that it matches as the Go pattern does.

A pattern that can't be written both ways (a multi-line `^`, or a class
that would run to hundreds of ranges) is left out, named under `x-rules`,
and reported.

### Types

| Go | Schema |
| --- | --- |
| `int8`, `int16`, `uint8`, `uint16`, `uint32` | `integer` with the `minimum` and `maximum` the type holds. `int32` and `int64` have a `format`; `uint` and `uint64` a `minimum` of 0. A rule's limit can narrow these and never widen them |
| Struct | A named component, with fields by their `json` tags; embedded structs flattened. See [Component names](#component-names) |
| `time.Time` | `string`, `format: date-time` |
| `date.Date` | `string`, `format: date` |
| `numeric.Decimal` | `string`, `format: decimal` |
| A named type with constants | `enum`, as a component of its own. An integer enum also lists its constants' names as `x-enum-varnames`, without the type's name in front: `PriorityNone` is `None`, which orval writes as `Priority.None` and oapi-codegen, with `always-prefix-enum-values`, as `PriorityNone`. A name that would be empty, start with a digit, or repeat another is kept whole |
| `db.JSON[T]` | T's schema |
| `*db.Paginator[T]`, `SimplePaginator`, `CursorPaginator` | The shape their `MarshalJSON` writes (`data`, `current_page`, `next_page_url`, `per_page`, and so on), as a component such as `PostPaginator` |
| Doc comments | An operation's summary and description; a schema's, property's, and package's (tag's) description. A `Deprecated:` paragraph marks an operation, schema, or property deprecated |

Operations are tagged by the handler's package. An operation's ID is its
route's name, or else its handler, such as `posts.index`; a closure
handler has no `operationId` unless the route is named. The second
operation to want an ID has its method added: a route that answers PUT and
PATCH is `posts.update` and `posts.update.patch`. The routes' names are
given out before any handler's, so a name is never taken by a handler. An
ID that is taken even with its method, as when one handler answers three
GET routes, is numbered (`posts.index.get.2`) and reported with the route
that has it, since which route gets the number depends on their order. The
fix is Laravel's own: `route.Get("/archive", posts.Index).Name("posts.archive")`.

A generic handler, a method of a generic type, or a generic handler
factory (`route.Get("/products", ListOf[Product]())`) is documented with
the type arguments the application uses it with. When the application uses
it with one list of types, every route gets those types. When it uses it
with several, each route is matched to its `*routing.Router` registration
by HTTP method and the path the source shows, including constant
`Prefix(...)` chains and `Prefix(...).Group(...)` callbacks. When no
single list matches, each type parameter is documented by its constraint,
with a warning (for a closure factory, only when the closure uses the
type parameter).

### Component names

A component is named after its type: `Post`, or `EnvelopePostList` for an
`Envelope[[]Post]`. A type that is both read and written has two
components, since what a request requires isn't what a response holds:
`Post`, and `PostInput` for the request.

A form with rules that a handler binds without validating has a component
of its own, `PostUnvalidated`, with the fields and none of the rules. It
has that name whether or not another handler validates the form, so the
validated form is `Post` whichever is read first. A form with no rules
anywhere in it is the same either way, and has one component.

A form that a function validates by [rules it passes](#rules-the-handler-passes)
has a component named after the form and the function: `PostRename` for
`Rename`, whichever routes call it, and even when the rules are the
form's own, so that changing a rule never renames it. These are named
after every other component, so a type of the application keeps its name:
if the application has a `PostRename` of its own, the body is
`PostsPostRename` for a function in package `posts`, and the command reports
it. A function that passes rules for one form in two calls has no one body
to name, and each is written out in its operation.

Two types of one name in different packages can't share a component. The
first to be documented keeps the name, and the next has its package's name
in front: `teammembers.ChangeRole` is `TeammembersChangeRole`, and a
package named `team_members` would give `TeamMembersChangeRole`. If that is
taken too, more of the package's path goes in front, and then a number. The
command reports each clash, since a renamed type is the way to choose the
names:

```
handlers/teammembers/teammembers.go:11: POST /api/teams/{team}/role: app/handlers/teammembers.ChangeRole is documented as TeammembersChangeRole, as app/handlers/members.ChangeRole is already ChangeRole: rename one of the types to choose their names
```

The document is complete either way, so this report doesn't fail
`--strict`.

### Tags

Each package's operations form a group, which the package's doc comment
describes, and the groups are listed by name. `Options.Tags` puts the ones
it names first, in its order, and its descriptions replace the comments':

```go
openapi.New(openapi.Options{
	Tags: []openapi.Tag{
		{Name: "Auth"},
		{Name: "Teams", Description: "Teams and their members."},
	},
})
```

A group that several packages share, through `//openapi:tag`, takes the
first package's comment, and when more than one package describes it the
generator warns until `Options.Tags` does. A name that no operation has is
a warning too.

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
`current_password`) get plain `minLength` and `maxLength`, and so do fields
with a `Regex` of their own or a rule that is written as a pattern, such as
`Alpha`: two patterns would need an `allOf`, which
client generators such as orval turn into code that doesn't compile. For a
pattern that rejects surrounding whitespace, such as a slug's, the plain
lengths are exact. A limit over
1000 characters is more than a pattern can count and goes to `x-rules`. If
the application removed the `TrimStrings` middleware, set
`ExactLengths: true` for plain `minLength` and `maxLength` everywhere.

`enum`, `format`, and `Regex` patterns are checked against the value as
sent, so a client that pads an email address with spaces is accepted by the
application and rejected by the document.

## Directives

A directive is a comment in a doc comment that says what the code can't. It
is written as Go's own directives are, `//openapi:name arguments` with no
space after the slashes, so `go doc` leaves it out and `gofmt` keeps it at
the end of the comment.

```go
// Activity is one entry in an activity feed.
type Activity struct {
	SubjectType string `json:"subject_type"`
	//openapi:type subject_type: task=TaskSubject | project=ProjectSubject | nil
	Subject any `json:"subject"`
	//openapi:freeform
	Changes map[string]any `json:"changes"`
}

// Export sends the month's orders.
//
//openapi:response 200 text/csv "The orders, a row each."
//openapi:response 402 "The plan doesn't include exports."
//openapi:header 200 X-Row-Count int "How many orders the file has."
func Export(r *web.Request) *web.Response { return exporter(r) }
```

Three rules decide what a directive does:

1. **A fact the code proves beats a directive.** A status the handler
   returns, a typed field, a rule's values: these stay as read.
2. **A directive beats a gap or an open schema.** It adds a response the
   walk can't see, or says what an `any` holds.
3. **For prose, the directive wins.** A summary, description, or tag
   replaces the doc comment's.

| Directive | On | Effect |
| --- | --- | --- |
| `//openapi:summary <text>` | Handler | The operation's summary, in place of the doc comment's first sentence |
| `//openapi:description <text>` | Handler, type, field | The description, in place of the doc comment's. Repeat it for more lines; an empty one is a paragraph break |
| `//openapi:tag <name>` | Handler, package | On a handler, its tags, in place of its package's; repeat for several. On a package clause, renames the package's tag, which keeps the package's doc comment as its description |
| `//openapi:response <status> [<body>] ["<description>"]` | Handler, middleware | A response the walk didn't find, the body of one it found open, or the description of one it found. Repeatable |
| `//openapi:header <status> <Name> [<type>] ["<description>"]` | Handler, middleware | A header of that response, or of every response when the status is `*`. Repeatable |
| `//openapi:type <members>` | Field, type | What an open value holds, or the values a string or number takes |
| `//openapi:freeform` | Field, type | An open value is meant to be open: `{}` for `any`, an object with any properties for a map of `any`. No warning |
| `//openapi:example <value>` | Field, type | An example, as JSON; for a string, the text itself will do. Repeatable |
| `//openapi:deprecated [<reason>]` | Handler, type, field | Marks it deprecated, with the reason appended to the description |
| `//openapi:hide` | Handler, package | Leaves the operation, or every operation of the package, out of the document |

A function that returns a closure handler (and contains a handler literal
in its body) takes handler directives on its doc comment, and a function
that returns a closure middleware (and contains a middleware literal in
its body) takes `//openapi:response` and `//openapi:header` there. A
factory's plain doc comment isn't read as a summary or description, and
an inline closure takes no directives.

### Response bodies

| Body | Meaning |
| --- | --- |
| none | Laravel's error body for a status of 400 or more, and no body below that |
| `@error` | Laravel's error body, `{"message": "..."}` |
| `@empty` | No body |
| `text/csv`, `application/pdf`, ... | That media type: a string for `text/*`, else binary |
| `Task`, `[]responses.Task`, `map[string]int` | The JSON of that Go type |

A Go type is read as the file reads it, so `responses.Task` needs the file
to import `responses`. To name a type of a package the file doesn't import,
without adding an import for a comment's sake, give the import path:
`"app/support/responses".Task`, or `[]"app/support/responses".Task`.

### Headers

```
//openapi:header 200 X-Total-Count int "How many tasks there are."
//openapi:header 429 Retry-After
//openapi:header * X-Request-Cost float64
```

- **The status** is a response the operation has, from the code or from
  `//openapi:response`: a header doesn't add one. `*` on a handler is
  every response the handler answers with. On a middleware, a status is
  the middleware's own response, and `*` is every response it passes on.
- **The type** is a Go type, and a string when left out: a string, a
  number, a bool, `time.Time`, or a named type of one of those, such as
  an enum, which is a `$ref` to its component.
- **A header the code already shows** takes the directive's description,
  and its type when the code shows a string. A header Laravel sets keeps
  Laravel's type. A directive that adds neither is redundant.
- A declared header is never `required`.

### Types and values

```
//openapi:type TaskSubject | CommentSubject | nil       one of these types, or null
//openapi:type kind: order=Order | refund=Refund        the property kind chooses
//openapi:type "asc" | "desc"                           one of these values
```

- **Types** are for a field or type whose JSON can't be read: `any`, an
  interface, a map of `any`, a type with its own `MarshalJSON`. They are
  written as `oneOf`. If one type has every property another requires, a
  value could match both, so the union is written as `anyOf` and reported:
  name the property that tells them apart.
- **A property that chooses**, such as `subject_type` for `subject`, is a
  sibling of the field, so the struct itself states the choice. The struct
  becomes `oneOf` a case component for each value (`ActivitySubjectTask`)
  and a `discriminator` whose `mapping` sends each value to its case, with
  no properties of its own. Each case is the whole struct for its value:
  `allOf` the properties every case has, which are a component named
  after the struct (`ActivityBase`), and an object in which the property
  is a `const` and the field is that value's type. `| nil` makes the field
  nullable in every case. A struct with no other property has no base, and
  its cases are plain objects.

  ```json
  "Activity": {
    "oneOf": [{ "$ref": "#/components/schemas/ActivitySubjectTask" }, …],
    "discriminator": { "propertyName": "subject_type", "mapping": { "task": "#/components/schemas/ActivitySubjectTask", … } }
  },
  "ActivityBase": { "type": "object", "properties": { "id": …, "created_at": … }, "required": [ … ] },
  "ActivitySubjectTask": { "allOf": [
    { "$ref": "#/components/schemas/ActivityBase" },
    { "type": "object",
      "properties": { "subject_type": { "type": "string", "const": "task" }, "subject": { "$ref": "#/components/schemas/TaskSubject" } },
      "required": ["subject_type", "subject"] }
  ] }
  ```

  The struct keeps nothing beside its `oneOf` because client generators
  read `oneOf` as "the value is one of these types": with properties
  beside it, openapi-generator's Dart doesn't compile, and
  openapi-python-client, Kiota, and swift-openapi-generator drop them. If
  the application has a type named as the base would be, the base is
  numbered (`ActivityBase2`).
- **Values** are for a string or number whose rules are built when the
  request arrives, such as `rule.In(sorts...)` over a list made in a loop.
  They are the field's `enum`, or its items' for a slice.

### What is reported

Each of these is a warning, with the directive's file and line, and fails
`--strict`:

| Mistake | Example |
| --- | --- |
| Not a directive | `//openapi:sumary`: "did you mean //openapi:summary?" |
| A space after the slashes | `// openapi:tag Tasks` is an ordinary comment, and ends up in the description |
| Detached | A blank line between the directive and its declaration, or a directive inside a function body |
| In the wrong place | `//openapi:summary` on a type; `//openapi:hide` on a field; a handler's directive on a function that can't be a handler |
| Malformed | A missing or extra argument, a status that isn't one, a body on a 204, a type that can't be found, a header's name that isn't one or its type that isn't a single value, `//openapi:header` for `Content-Type`, text that isn't JSON |
| Given twice | A second `//openapi:summary`, `type`, `freeform`, `deprecated`, or `hide`; one header declared twice for a status |
| Names a response that isn't there | `//openapi:header 404 X-Reason` on an operation with no 404 |
| Redundant | `//openapi:response 422` on a handler that validates; `//openapi:header 200 X-Queue` on a handler that sets it; `//openapi:freeform` on a `string`; values that the rules already list; a summary equal to the doc comment's |
| Contradicting the code | `//openapi:response 200 Other` where the handler returns a `Task`; `//openapi:header 302 Location int`; `//openapi:type` on a typed field; values the rules don't allow; an example of the wrong type |

A redundant directive is reported because it will go stale: the code can
change and the comment won't. Where a directive contradicts the code, the
code's version is kept.

A directive is checked where it is written. Its spelling and place, the
types that `//openapi:type`, `//openapi:response` and `//openapi:header`
name, a declared response's status and body, and a declared header's
status and name are checked on every handler, middleware and
type the generator reads, whether or not a documented route reaches it: a
hidden handler, a handler on a web route, a middleware that no route runs,
a type that no body holds. So is a handler's `//openapi:summary` or
`//openapi:deprecated` that repeats its doc comment. A directive is
compared with what the code does, as redundant or contradicting, on
documented routes only.

## Summaries

A summary is the first sentence of a handler's doc comment, or its
`//openapi:summary`. A closure handler has no summary unless it comes
from a factory's `//openapi:summary`. The generator never writes one of
its own: a summary made from a handler's name says nothing the path
doesn't.

When some operations have none, the command says so on standard error:

```
12 of 75 operations have no summary: --undocumented lists their handlers
```

`--undocumented` lists each handler once, with its position and routes, and writes no document.
`Options.RequireSummaries` makes each a warning, so that `--strict` fails
until every handler has a summary.

## Warnings

Whatever can't be read is left out or left loose, and reported with its
route and position:

```
routes/api.go:10: GET /api/legacy: the handler app/routes.API.func2 couldn't be read (dead code or a constant condition before it makes its number uncertain), so its request and responses aren't documented: declare it as a function
models/models.go:50: GET /api/tickets: map[string]any holds values of any type: its schema is an object with any properties. Use a struct to document them
handlers/tickets/forms.go:156: PUT /api/tickets/{ticket}/name: the rules of Name are a list built when the request arrives, so they can't be read
handlers/tickets/tickets.go:88: POST /api/tickets: the header "X-Queue" is set on a response that can't be followed back to the call that builds it, so it isn't documented: declare it with //openapi:header
handlers/tasks/tasks.go:43: //openapi:sumary isn't a directive: did you mean //openapi:summary?
```

The command prints warnings and still writes the document. With `--strict`
it exits 1 instead, which keeps an undocumented route out of the main
branch.

## Not supported

- **Cookies.** `WithCookie`, `WithoutCookie`, and a `Set-Cookie` header
  aren't documented.
- **Headers that Laravel adds to every response**: those of
  `middleware.CacheHeaders`, `middleware.SecurityHeaders`, and CORS, and
  `X-Request-Id`.
- **The headers of an error type of the application's own**, from its
  `Header() http.Header` method, and the 429 and rate-limit headers of
  `rate.Attempt` called in a handler: declare them with
  `//openapi:response` and `//openapi:header`.
- **A header set through a reassigned response**, as in
  `res = res.WithHeader(...)`, or on a response handed to a helper. It is
  a warning: chain `WithHeader` onto the call that builds the response,
  or declare the header with `//openapi:header`.
- **Routes that answer every method** (`route.Any`), which OpenAPI can't
  express.
- **A generic handler whose route can't be matched to its registration.**
  When the application uses a generic handler with several lists of types,
  each route is matched by method and the path the source shows (including
  constant `Prefix(...).Group` chains). A registration whose path or
  `Match` methods aren't constants, one made through a helper or a
  variable, or registrations with different types whose known paths match
  the same route can't be told apart: each type parameter is documented by
  its constraint, with a warning. Call the handler from a plain function
  for each route to document its types.
- **Closures that can't be singled out.** A closure handler or closure
  middleware is documented when the generator can tell which function
  literal the route table means, including closures inside `Group`
  callbacks and closures returned by factories. These stay unsupported,
  each with a warning:
  - closures after dead code or a constant condition that can't be
    settled;
  - package-level `var` and `func init()` closures (a package `var`
    holding a factory's result, such as `var Ops = RequireTeam("ops")`,
    still works);
  - range-over-function closures;
  - handler decorators that share one closure across routes;
  - `web.WrapMiddleware` closures.

  Closure lookup relies on how the Go compiler names closures, which Go
  doesn't specify. At the start of each run, a canary checks the active
  Go toolchain's names against the modelled shapes. If they have changed,
  closure resolution is off for the run, with one warning at the first
  closure; an application without closures gets none.
- **The web group's routes.** Only JSON routes are documented by default;
  `Include` can widen that.
- **More than one application per `Package` value.** Call `openapi.New`
  once per application, as `bootstrap.Options()` does.
- **Webhooks.**
- **Statuses that aren't constants**, and responses chosen through an
  interface or a function value (declare them with `//openapi:response`).
- **Conditional rules.** `When(...)` is named in `x-rules`; the schema
  doesn't change with the condition.
- **`any`, `map[string]any`, and types with a custom `MarshalJSON`**: an
  open schema, with a warning, until `//openapi:type` or
  `//openapi:freeform` says what they are. A slice of `any` has no
  directive for its items.
- **Rules built at run time**: a `[]validation.Rule` assembled in a loop, a
  rule held in a variable, a limit that isn't a constant, a list of fields
  spread into `ValidateInto`, `ValidateInInto`, or `QueryInto`, and `In`
  over a list that is built or changed at run time (declare the values
  with `//openapi:type`).
- **Lists changed through an alias**, such as a slice passed to a function
  that writes to it: the generator sees only assignments, appends, and
  addresses taken in the list's own package.
- **Conditions that aren't constants.** Both branches of an `if` on a
  request's value are read; `WithStatus` and `WithHeader` are read wherever
  they are in the function, reachable or not. A header that such a
  statement sets on a response held in a variable is documented as
  optional.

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

## Development

The decisions behind the package, and how a change is expected to fit
them, are in [CONTRIBUTING.md](CONTRIBUTING.md).

The commands are in the `Makefile`; `make help` lists them. They need only
Go and `make`: the toolchain line in `go.mod` pins the Go version, which
the `go` command downloads when it is older, and `tools/go.mod` pins
golangci-lint and govulncheck.

```sh
make test         # unit and golden tests
make test/example # the example's tests, against its running API
make test/latest  # the tests against the newest go.laravel.com
make golden       # rewrite the golden files
make audit        # every check CI runs on a push; run it before pushing
make tidy         # tidy every module and format the Go files
make generate     # write the example's document
make ui/update    # download the docs UIs at the versions in the Makefile
make ui/check     # check the UIs' committed files are what ui/update writes
make fuzz         # search for new fuzz inputs, FUZZTIME=1m per target
```

`internal/generator/testdata/app` is a fixture application; its document
and warnings are in `testdata/openapi.golden.json` and
`testdata/warnings.golden.txt`. `testdata/misuse` is a second one whose
directives are all wrong, with the warnings in `testdata/misuse.golden.txt`.
The pattern tests need `node` on the `PATH`, and are skipped without it.
The fuzz tests run their seeds with `make test`.

golangci-lint and govulncheck are pinned in `tools/go.mod`, a module of
its own, so that they stay out of the requirements of an application that
installs the package. golangci-lint runs its default linters, staticcheck
among them, and two rules of revive that keep every exported identifier
and every package documented, as `.golangci.yml` sets. Upgrade one there:

```sh
cd tools && go get -tool github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
```

To move to a newer Go, change the toolchain line in `go.mod`,
`example/go.mod` and `tools/go.mod`; the `go` line is the oldest Go the
package supports, and stays as low as the code allows.
