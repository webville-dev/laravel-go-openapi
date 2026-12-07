# Changelog

All notable changes to this module are listed here. Versions follow
[semantic versioning](https://semver.org); before v1, a minor version can
change the API.

A change to the generated document, for the same application, counts as a
change here too: an application that runs `openapi:generate --check` in CI
sees it as a stale document after an upgrade.

## v0.5.0 — 2026-12-07

- Closure handlers and closure middleware are documented when the
  generator can tell which function literal the route table means,
  including factories (plain and generic) and `Group` callbacks. Handler
  factories accept handler directives on their doc comments, and
  middleware factories accept `//openapi:response` and `//openapi:header`;
  a factory's plain doc comment isn't read as a summary, and inline
  closures take no directives. Package-level `var` and `func init()`
  closures, range-over-function closures, closures after dead code or a
  constant condition that can't be settled, handler decorators that share
  one closure, and `web.WrapMiddleware` closures stay unsupported with a
  warning. A run-time canary turns closure resolution off with a warning
  if a future Go release changes how closures are named. Applications with
  closures get a different document, so `openapi:generate --check` reports
  the committed document as out of date until it is generated again.
- A generic handler, or a method of a generic type, registered with
  several lists of type arguments is now matched to each route by HTTP
  method and the path the source shows on `*routing.Router` (`Get`,
  `Post`, `Put`, `Patch`, `Delete`, `Options`, and `Match` with constant
  methods), including constant `Prefix(...)` chains and
  `Prefix(...).Group(...)` callbacks. Those routes are documented with
  their concrete types instead of their type parameters' constraints, and
  their warnings go away. Applications with such routes get a different
  document, so `openapi:generate --check` reports the committed document
  as out of date until it is generated again.
- `auth.Can`, `auth.Allows`, `auth.Ability.Allowed`, and
  `auth.GuestAbility.Allowed` are read. A denial is their `false`, so they
  add no 403 and drop the policy's denials (`auth.Deny`, `auth.Allow`,
  `auth.DenyAsNotFound`, `auth.DenyWithStatus`, and
  `&auth.Denial{Status: code}`), returning only the policy's other errors,
  such as the 404 of a row it looks up.
- Authorization denials now travel on the error value instead of being
  recorded where they are written, and are documented only where that
  error reaches `web.Fail`. `&auth.Denial{Status: code}` with a constant
  status is read the same way.
- An application that calls `auth.Can`, `auth.Allows`, or `Allowed` gains
  the policy's real error statuses and loses denial statuses that can't be
  sent; an `auth.Authorize` or `auth.AuthorizeFor` whose error isn't
  passed to `web.Fail` (such as one that calls `web.Abort(403)` instead)
  no longer documents the policy's denial statuses. For those
  applications, `openapi:generate --check` reports the committed document
  as out of date until it is generated again.

## v0.4.0 — 2026-12-07

- Response headers are documented. A response now has `headers` for what
  the code sets on it: `WithHeader` and `res.Header.Set` or `Add` in a
  handler or a helper, on `web.Abort`, `web.Fail` and a `web.Error`
  literal's `Header` too; `Location` on a redirect; `Content-Disposition`
  on `web.Download`, `DiskFile`, `DiskDownload`, `Attachment` and
  `StreamDownload`; the rate-limit headers of `middleware.Throttle`, on
  its 429 and on the responses it passes on; and what a middleware of the
  application sets on the response of `next(r)`. A header is `required`
  only when every response of the status is shown to have it, a constant
  value is an example, and `Content-Type` and cookies are left out. The
  README's "Response headers" section has the rules.
- `//openapi:header <status> <Name> [<type>] ["<description>"]`, on a
  handler or a middleware, declares a header the code doesn't show, or
  describes or types one it does. A status of `*` is every response.
- An application that sets headers, redirects, sends downloads or uses
  `Throttle` gets a different document, so `openapi:generate --check`
  reports its committed document as out of date until it is generated
  again. A generated client sees the new `headers` and nothing else
  changes. There are new warnings too, which fail `--strict`: a header
  whose name isn't a constant, one set on a response that can't be
  followed to the call that builds it or whose status isn't known, and a
  `web.Error`'s `Header` that isn't a literal. A middleware's warning for
  a directive it doesn't take now names `//openapi:header` beside
  `//openapi:response`.
- A `//openapi:type` or `//openapi:response` directive is checked wherever
  it is written. One on code that no documented route reaches was checked
  for its spelling and place alone: on a hidden handler, a handler that is
  on no route or on one the document leaves out, a middleware that no
  route runs, or a type or field that no body holds. A type it names that
  the file can't see, a union that can't be read, `//openapi:type` beside
  `//openapi:freeform`, a status that isn't one, and a body on a status
  that has none are now warnings there too, worded as they are on a
  route. An application with such a directive gets warnings it didn't
  have, and fails `--strict` until the directive is fixed or removed. The
  document is the same.
- A handler's `//openapi:summary` that repeats its doc comment's first
  sentence, and its `//openapi:deprecated` beside a `Deprecated:`
  paragraph, are reported on every handler, not only on documented ones.
- `//openapi:response` on a middleware type's `Handle` method is a
  warning. It never had an effect: a middleware type's responses are read
  from the type itself.

## v0.3.0 — 2026-12-04

- The package needs `go.laravel.com` v0.2.0, which an application gets
  when it upgrades this package. That release changed abilities to
  `func(ctx context.Context, user *U) error`, among other things, so the
  application's own code may need its changes too. The document of an
  application that already built against v0.2.0 is the same.
- The rules a handler passes to `r.ValidateInto(&form, rule.Field(...))`,
  `r.ValidateInInto` and `r.QueryInto` are documented. They were ignored:
  the request was documented by the struct's own `Rules()`, which Laravel
  doesn't run for such a call, or with no rules at all. An operation that
  passes rules now has them in its body or its query parameters, with the
  required fields and the 400 of a required query parameter. A named
  struct's body is a component named after the struct and the function
  that passes the rules, such as `SquadRename`, since the struct's own
  component stays the struct by its own rules: a generated client has a
  new type for that body where it had the struct's. A list of fields
  spread into the call can't be read: the fields are documented without
  rules, with a warning.
- `auth.AuthorizeFor`, which asks a policy about someone other than the
  request's user, is read as `auth.Authorize` is: a 403, and whatever the
  policy answers with, such as the 404 of a row it looks up. An operation
  that calls it has those responses now.

## v0.2.0 — 2026-12-03

- `Options.UIAssets` has the application serve the docs UI itself, so the
  page works offline and the browser reaches no other host. The new
  `swaggerui` and `scalarui` packages hold the UIs, gzipped, at the
  versions the CDN pages load: `UIAssets: scalarui.Files`, or
  `UI: openapi.SwaggerUI, UIAssets: swaggerui.Files`. A binary grows, by
  about 1.4 MB for Scalar and 0.5 MB for Swagger UI, only when the
  application imports one; the module's download grows by about 2 MB for
  everyone. A `UIAssets` without the chosen UI's files stops the
  application starting.
- A third route, `GET /docs/api/assets/{file}`, named `openapi.assets`,
  serves the page's script and the files in `UIAssets`, behind
  `Options.Middleware`. It is left out with the other two by
  `Options.Disabled`. An application that listed the package's routes by
  name has one more.
- The pages have no inline script, and put the request's nonce
  (`vite.WithCSPNonce`) on their tags, so they work under a
  Content-Security-Policy without `'unsafe-inline'` for scripts. The README
  says what each UI needs.
- Swagger UI's validator is off: the page no longer sends the document's
  URL to `validator.swagger.io`.

## v0.1.0 — 2026-12-03

The first release.

- `openapi.New` registers the package with a Laravel Go application:
  the `openapi:generate` command, `GET /docs/api` with Scalar or Swagger UI,
  and `GET /docs/openapi.json` with the document embedded in the binary.
- The document is OpenAPI 3.1, read from the route table, handlers, form
  structs, `Rules()`, query structs, middleware and response types.
- `//openapi:` directives in doc comments say what the code can't.
- `openapi:generate --check` fails when the committed document is stale, and
  `--strict` when anything is left undocumented.
- `Package.Generate` and `Package.Report` return the document, its warnings
  and its summary coverage from Go code, for tests and tools.
