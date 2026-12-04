# Contributing

This file holds the decisions behind the package and the reasons for them, so
a change you make fits the ones already made. What the package does is in the
[README](README.md). How to run things is in the README's
[Development](README.md#development) section and in `make help`.

Run `make audit` before you push. CI runs the same targets, and a pull request
merges once they pass on its latest commit.

## What the package promises

Every change is measured against these four promises.

### The code is the source

The document is read from the application's route table, handlers, forms,
`Rules()` and response types by static analysis. Handlers stay
`func(*web.Request) *web.Response`, and no YAML, struct tag, typed handler
signature or design DSL describes the API a second time. Doc comments supply
the prose: a handler's first sentence is its summary.

The document is built by a command, in development and CI, and committed. It
is never built at server start: a deployed application serves the committed
document and has neither its source nor a Go toolchain.

A `//openapi:` directive says only what the code cannot say. Three rules decide
between a directive and the code:

1. A fact the code proves beats a directive that says otherwise.
2. A directive beats a gap or an open schema.
3. For prose (summaries, descriptions) the directive wins.

A directive that repeats or contradicts the code is a warning, because a
repeated fact goes stale. When a new fact could come from a directive or from
reading more source, read the source: the 403 a middleware returns is found by
walking the middleware, not by annotating the route. Before teaching the
generator a new pattern, check what Laravel does with a real handler. The
limit is cost. Analysis that would only save one line in an application is not
worth building; a warning that tells the developer what to write is.

### A warning instead of a guess

Whatever the generator cannot read is left out or left loose, and reported as
`file:line: METHOD /path: message`. It never invents a summary, a status code
or a schema to fill the gap. A warning says what was left out and, where it
can, what to write instead.

There are two kinds of report, and the test for which to use is whether the
developer has a cheap fix:

- A **warning** (`g.warn`) names something the developer can fix in a line or
  two, such as an operation-ID collision that `.Name(...)` settles. It fails
  `--strict`.
- A **note** (`g.note`) records a choice the generator made where the only fix
  would be renaming a Go type, such as two types wanting one component name.
  It is printed and passes `--strict`.

A source-load failure fails the whole run. A single construct that can't be
described is a warning, and the rest of the document is still written.

### The document is true and usable

True means the document describes what the server accepts and returns, no more
and no less. Where OpenAPI has no exact keyword for a rule, the rule stays in
`x-rules` rather than becoming a keyword that is nearly right. A union is
`anyOf` unless its shapes are provably disjoint. The README's
[What is read from the code](README.md#what-is-read-from-the-code) section
lists each case.

Usable means client generators accept it. These shapes exist because a
generator rejected or mistyped the obvious one, so keep them when you touch
the code that writes them:

- One `pattern` per field, with plain length keywords beside it. No `allOf`
  of patterns.
- A discriminated union is a bare `oneOf` whose cases are each a whole
  `allOf: [Base, {...}]`.
- A field whose `In` rule lists every constant of a Go enum is a `$ref` to the
  enum's component.
- A binary body is `application/octet-stream`, not `*/*`.
- Every pattern compiles both as ECMA-262 with the `u` flag and as Go RE2.
- OpenAPI stays at 3.1.0 until the common generators read 3.2.

A change to the shape of the document is checked against real client
generators before release, not only against a validator: a document can be
valid and still generate wrong clients. When a change is made for a client
generator, reproduce the failure with that generator and check the new
document with it.

### The same source gives the same bytes

`--check` compares bytes, so the document depends only on the source and the
resolved `Options`. It never reads the environment, the clock or map iteration
order. Objects are written through the ordered maps in `internal/spec`; an
unordered collection is sorted where it enters the document. Route
registration order, field order and the order of `Options.Tags` are kept,
because they mean something to the reader. The order of warnings is
reproducible too, and so are the indentation and the final newline.

## Configuration

The package is configured through `Options` and nothing else. It reads one
environment variable, `OPENAPI_DOCS`, once, in `Register`. That one exists
because whether the docs are served is the setting that differs between
environments; turning them off stops the routes and leaves `openapi:generate`
working. Paths and the UI choice do not differ that way, and environment
variables for them were removed. An application that wants them can read its
own environment into `Options`.

Every default lives in `Options.withDefaults()`, and the zero `Options` works.
`Register` resolves the options once and stores the result, and the generator
and the docs page read resolved values. A new option gets its default there
and states it in the field's doc comment. Tests of the generator resolve
options the same way instead of repeating defaults.

Options that decide where the document is written or how it is served change
none of its bytes. A setting that can't work is an error from `Register`, so
the application fails at startup rather than on the first request.

Before adding a setting, check that applications of this kind commonly have
it. Removing a feature removes its tests and its README text in the same
change.

## Errors and panics

The package returns errors and leaves the decision to the application. It
contains no `panic`, `log.Fatal` or `os.Exit`.

- **Messages** start with `openapi:` and say what was being done ("reading
  ...", "writing ..."), so the developer can act without a stack trace.
- **Wrap with `%w`** when a caller can usefully match the cause
  (`fs.ErrNotExist`, `exec.ErrNotFound`). Use `%v` when the cause is only
  text.
- **A failed `--check` or `--strict` is an answer, not a fault.** The command
  did its work and the answer was no, so it returns `*console.ExitError` with
  code 1, and nothing reaches the application's error reporter. Other
  failures stay ordinary errors, so they are reported. `--strict` decides
  before anything is written.
- **Diagnostics go to stderr**, so `--stdout` can be piped.
- **`Report` returns a nil `*Report` with an error**, never a partial one, and
  `Generate` returns no document and no warnings with an error.
- **Load errors name the real cause.** A missing directory, a missing
  `go.mod` or a missing `go` binary is diagnosed after the load fails, and
  each compile error is shown once.
- **The document is written atomically**: a temporary file beside the target,
  closed, then renamed over it, keeping the old file's permissions and
  following a symlink to its target. The temporary file is removed on
  failure. A reader never sees half a document. This needs write access to
  the directory, and there is no in-place fallback, because that fallback is
  what serves torn JSON.
- **The spec route answers in JSON whatever the `Accept` header.** It serves
  the embedded document, and reads the file from disk only when the embedded
  one is missing. Missing from both is a 404 that says which command to run.
  Any other read failure is a 500 that does not expose the file-system error
  to the client, while the application's reporter still gets it. An error
  from the application's own file system can't take over the response by
  unwrapping.

Left to the host on purpose: redacting error text, and recovering from panics
in general.

### The one `recover`

`Generate` has a single deferred `recover`. It turns a panic in the generator
into an error that names the route being read, says it is a bug in this
package and carries the stack. The partial result is thrown away. It is placed
after `Options.Include` runs, so a panic in the caller's function stays the
caller's. It covers the whole run and not each route, because the generator's
state is half-written after a panic.

It is a net, not a fix. It cannot catch a stack overflow or a panic on one of
the loader's goroutines. A crash is fixed where it starts, in the walk that
met the unexpected syntax or type, with a test, and the `recover` stays as it
is.

### Input that is valid Go must not crash the generator

- Type assertions on AST nodes use the comma-ok form, and parentheses are
  removed with `ast.Unparen`. Valid Go can fail a bare assertion.
- Every recursive walk over types or expressions carries a cycle guard. The
  guard means "already inside this one", not "seen before", so a type used
  twice is still expanded twice. There is no depth limit, since a limit would
  drop valid deep models.
- A recursive container becomes a component that refers to itself. A loop
  with nothing in it gives one located warning and an open schema.

## Naming, comments and prose

### Names

The package follows the usual Go conventions; the points below are the ones
that needed a decision here.

- A name is read at its call site, with its package: `openapi.New`,
  `spec.Schema`, never a name that repeats the package.
- Initialisms keep their case: `SwaggerUI`, `XEnumVarNames`.
- Files and packages are one lowercase word.
- A type's methods all use the same short receiver name.
- A local never shadows an imported package or a builtin (`def`, not `spec`;
  `some`, not `any`).
- A helper is not named as if it were in the standard library (`nonEmpty`,
  not `slicesDeleteEmpty`). Where the standard library has the function, use
  it (`cmp.Or`).
- A rename changes no output: the document and the warnings stay identical.

### Comments

- Every exported identifier and every package has a doc comment; revive
  enforces it. `example/` is exempt because it is an application.
- A doc comment states the contract: the default, the edge cases, what the
  caller can rely on and why it is so. An option's comment gives its default,
  what it changes, and when it is checked. A comment that restates the name is
  removed. An unexported helper whose name says everything can go without.
- Refer to other identifiers with doc links (`[Options]`), and read the result
  with `go doc` as a user of pkg.go.dev will.
- Usage examples go in `example_test.go`, where they are compiled with the
  tests.
- Comments inside functions give the reason for the code, not a description
  of it.
- An exclusion in `.golangci.yml` carries a comment saying why.

### Prose

The README, the CHANGELOG, error messages and commit messages use plain
declarative sentences that say what the code does and why. Mappings go in
tables. Where a user will meet a limit, the README states it.

- A change in behaviour updates the README in the same commit.
- A commit subject is one sentence saying what the code now does: "Stop a
  struct that embeds itself overflowing the stack", "Say why the
  application's source couldn't be loaded".
- One commit per fix.
- A test name is a sentence about behaviour:
  `TestAFailedCheckIsAnAnswerAndNotAFault`.

## Layout

```
.                     package openapi: Options, Register, the command, the docs routes
internal/generator    reads the application and builds the document
internal/spec         the OpenAPI objects, with ordered maps
swaggerui/            Swagger UI's files, embedded, for Options.UIAssets
scalarui/             Scalar's files, embedded, for Options.UIAssets
example/              a Laravel application that uses the package (module app)
tools/                the pinned lint and vulnerability tools, and uiupdate (module tools)
```

- **One package with an API.** The import path ends in
  `laravel-go-openapi` and the package is named `openapi`. `swaggerui` and
  `scalarui` export only `Files` and `Version`, and import nothing but
  `embed` and `io/fs`. There is no `pkg/`, `cmd/`, `test/` or `docs/`
  directory.
- **`internal/generator` is one package on purpose.** Its files share one
  `generator` value: type information, diagnostics and components from one
  analysis. Splitting it would mean exporting that state and inviting import
  cycles. Split by file, and extract a package only when a second caller
  needs the code.
- **`internal/spec` holds what the document can contain.** Add a field when
  the generator has a use for it; the generator is what keeps the document
  valid.
- **`example/` and `tools/` are separate modules** so their dependencies stay
  out of the graph of anyone who imports the package. The root `go.mod` has
  no `tool` lines and no `replace`. `example/go.mod` keeps `replace => ../`
  so the example always builds against the checkout. The example runs on
  SQLite so it needs nothing installed, and keeps the starter kit's
  `LICENSE.md`, which its MIT licence requires.
- **The fixtures under `internal/generator/testdata` are nested modules**
  because the generator loads them as applications.
- **A test file is named for its subject**, like the file it tests. Some
  older test files are named for the review that produced them
  (`fixes_test.go`, `crashes_test.go`); add to a subject file instead.

### What ships

Go builds the module zip from every tracked file outside nested modules, and
a published version is permanent. `.gitattributes export-ignore` has no
effect on it. So the root module holds only what a user of the package needs:
source, tests, golden files, README, CHANGELOG, licence, and the two docs
UIs with their licences. Research notes,
scratch files, databases, `.env` files and personal agent configuration stay
out of the repository.

Nested modules are left out of the zip, which is why the fixtures are missing
when the tests run from the module cache. `Fixture(t, name)` skips in that
case and fails when `CI` is set.

### The framework's internals

`Register` finds the route table without any wiring in the application. That
relies on two things `go.laravel.com` does not promise: its routers share one
table, and a route's handler name has a known format. Recheck both when the
`go.laravel.com` requirement is raised.

## Tests

A test earns its place by catching a failure you can name.

- **A fix starts with a test that fails for the reason reported.** Run it
  before the fix and after, and see both results. A test that was never red
  proves nothing.
- **Test what a user can observe**, through the smallest public boundary that
  shows it: the document, the warnings, the command's output and exit code. A
  route in a fixture usually shows the wrong status, schema or warning
  without any hook in production code.
- **Where no input reaches a line without adding a hook to production code,
  write no test for it.** The same goes for guards that cannot be reached.
- **Verify by running.** A claim that something crashes, or is fixed, is
  settled by a reproduction, not by reading the code or someone's report.

### Fixtures and golden files

`internal/generator/testdata/app` is the fixture application for supported
code, and `testdata/misuse` the one whose directives are all wrong. Their
four golden files pin the whole document and every warning.

- Get a fixture's path with `Fixture(t, name)`, as the first thing in the
  test, before any deferred `recover`: its skip has to run outside one.
- `make golden` rewrites the golden files. Read the diff and be able to
  explain every changed line before committing it. A refactor changes none.
- A changed golden document is a changed document for users, and gets a
  CHANGELOG entry.
- Editing a fixture file moves line numbers, which changes
  `warnings.golden.txt`. That part of the diff is expected.
- For a new case, prefer a new handler or package in the fixture with a
  focused test over growing the main route table.

### Special cases

- **Stack overflows** cannot be recovered, so the tests in `cycles_test.go`
  run each case in a child process with a small stack and a timeout, and
  check the schema or warning it produces as well as that it finished. A
  regression fails one case instead of killing the test run. A new walk is
  tested with a cycle and with a type used twice.
- **Patterns** are compiled in Node with the `u` flag as well as in Go. These
  tests skip when `node` is missing and fail when `CI` is set.
- **Windows** checks files out with CRLF line endings and words its errors
  its own way. A weekly CI job runs `make test` and `make generate/check`
  there. A test doesn't match the `\n` of a checked-out file or an error's
  text; it compares with what the system's own call returns.
- **Fuzz tests** cover the regex translation and the union parser. Their
  seeds run in `make test`. Run `make fuzz` after touching either, and add
  any input it finds as a seed.
- **The example** has its own tests on in-memory SQLite, so they need no
  services; run them with `make test/example` after changing the example,
  and before a release. CI doesn't run them. Its committed `docs/openapi.json` is checked by
  `openapi:generate --check --strict` in `make audit/example`; after a change
  that alters it, run `make generate` and commit the result.

## Tooling

- **The Makefile is the one definition of every check.** CI calls make
  targets and contains no commands of its own, but for publishing the
  GitHub release, so a local run and a CI run cannot drift apart. A new
  check is a make target first.
- **Contributors need Go and make**, plus Node for the pattern tests. Keep it
  that way: no task runner, version manager or service is required.
- **The `go` line is the minimum for users** and stays as low as the code and
  `go.laravel.com` allow. **The `toolchain` line is the version development
  and CI use.** The root, `example` and `tools` `go.mod` files carry the same
  toolchain line; change them together.
- **Lint and vulnerability tools are pinned in `tools/go.mod`** and run with
  `go tool -modfile`. The README says how to upgrade them. Dependabot
  proposes upgrades for them, the example's modules and the Actions monthly.
- **The root module's requirements are raised by hand**, only when the code
  needs a newer version: they become the minimums of every application that
  installs the package. Users still resolve newer `go.laravel.com`
  releases, so CI runs `make test/latest` weekly, which tests a copy of the
  repository, fixtures included, against the newest `go.laravel.com`.
- **Tests run without `-race`.** Nothing in the package or its tests runs
  concurrently, and the race detector triples the test time. The first
  goroutine or `t.Parallel` brings it back.
- **A lint finding is fixed if it is real and settled by rephrasing if it is
  not.** Add an exclusion only when neither works. Review each hunk `go fix`
  proposes.
- **The docs UIs are at exact versions**, the same on the CDN pages and in
  the `swaggerui` and `scalarui` packages. Raise them deliberately, never
  to `latest`, as [The docs UIs](#the-docs-uis) says.

## The docs UIs

The pages load Swagger UI or Scalar from jsDelivr, or from the application
when `Options.UIAssets` holds the files. The `swaggerui` and `scalarui`
packages hold them for that.

- **They are subpackages of the root module, not modules of their own.** An
  application opts in by importing one, and only then does its binary grow.
  The cost is that every `go get` of the module downloads both UIs, about
  2 MB, used or not. That was accepted for one module, one tag and one
  release: separate modules would each need their own tags, and a version
  of the UI that could drift from the version the CDN page loads.
- **Each holds only what its page loads**, gzipped, and the licence files
  its licence asks to be passed on: Swagger UI's `LICENSE`, `NOTICE` and
  the notices of its bundle; Scalar's `LICENSE` and `THIRD_PARTY_NOTICES`.
  No source maps, and no other builds of the UI.
- **`make ui/update` writes all of it, and nothing is edited by hand**: the
  `.gz` files, the licence files, each package's `version.go`, and the
  version constants in `docs.go` that the CDN pages use. The two versions
  are variables at the top of the `Makefile`, so one edit there moves the
  CDN page and the embedded files together, and a test fails if they
  differ.
- **The download is checked.** `tools/uiupdate` takes the tarball from the
  npm registry, compares its sha512 with the registry's, and extracts only
  the files it lists. Scalar's tarball has no `LICENSE`, so that one comes
  from `scalar/scalar` on GitHub, at the release whose notes list the
  version, and has to read as the MIT licence.
- **The same input gives the same bytes.** The gzip header carries no name
  and no time. The compressed bytes can still change with Go's `compress`
  packages, so run `make ui/update` again when the toolchain line is
  raised and `make ui/check` fails.

To raise a version:

1. Read the UI's release notes, for a changed configuration or a new
   request to another host.
2. Change `SWAGGER_UI_VERSION` or `SCALAR_VERSION` in the `Makefile` and
   run `make ui/update`.
3. Review the diff: the version in three places, and the files' sizes.
   Change the versions the README names.
4. Run `make audit` and `make ui/check`. The weekly CI job runs
   `make ui/check` too; it is not in the push job because it needs the
   network.
5. Open both pages in a browser with `UIAssets` set and the network off,
   under the policy in the README's
   [Content-Security-Policy](README.md#content-security-policy) section:
   they render, "try it" works, and nothing asks for another host. Say in
   the README and the CHANGELOG what changed.

The pages hold no inline script or style. `init.js` starts the UI and reads
what it needs from its own `data-` attributes, so `html/template` escapes
every value as an attribute and a strict policy allows the page. A new
setting for a UI is a new attribute, not a script written into the page.

## Compatibility and releases

The module is v0: a minor version may change the API, and the CHANGELOG says
when one does. Three things count as a change for users:

1. The exported Go API.
2. The command's flags, output and exit codes, which applications run in CI.
3. The generated document for the same application. Any byte change makes a
   committed document fail `--check`, and a changed operation ID, component
   name, required field or response type can break a generated client even
   when no Go signature changes. The CHANGELOG says what clients will see.

The text of a warning is not a contract. Tests outside this module should not
match on it.

### Planned before v1

Warnings are strings today (`Report.Warnings`, and the `[]string` that
`Generate` returns). They will become an exported `Warning` type, and
`Generate`'s signature will change with it; the exact shape is still open.
Until then, add no API that makes callers parse warning text. A directive for
naming a component is also planned; when it exists, a component-name clash can
become a warning.

### Releasing

1. CI is green on the commit.
2. `make test/example` passes. It validates the example's document as
   OpenAPI 3.1 and checks it against the API's real responses, which
   `--check` doesn't.
3. The CHANGELOG section has the version and date.
4. From v0.2.0, `gorelease` against the previous tag agrees with the version
   number, and the document diffs are reviewed on their own.
5. Tag the root module, annotated, as `vX.Y.Z`, and push the tag. The nested
   modules are never tagged.
6. The release workflow then publishes the GitHub release with the
   CHANGELOG section (`make release/notes`), and fetches the version
   through proxy.golang.org as a new user would (`make release/proxy`),
   and asks pkg.go.dev to show it. Read the module zip it lists: only what
   should ship. Don't ask the proxy or `sum.golang.org` for the version by
   hand in the first minutes after the push. Asked too early, they can
   remember the miss for hours: v0.2.0 waited nine. v0.3.0 missed too,
   asked 5, 10 and 15 minutes after the push, so a miss isn't only from
   asking early; each ask now prints the proxy's error. If the workflow's
   three asks all miss, run `make release/proxy VERSION=vX.Y.Z
   PROXY_WAIT=0` once, hours later, instead of asking again soon.

A tag is permanent, and so is the README that pkg.go.dev shows for it. A bad
release is fixed with a `retract` directive in a higher version. Tags are
never moved or deleted, and `main` is never rewritten.

## Proposing a change

- For anything larger than a fix, say concretely what you will build and what
  the document or API will look like before building it. A decision can only
  be made about something specific.
- Keep to the change in hand. A bug found while doing something else is
  reported or fixed in its own commit.
- When a review produces more than is worth doing now, do what matters and
  write the rest down in an issue.
- The README's [Not supported](README.md#not-supported) section is the list of
  known gaps. A feature that closes one removes it from that list.
