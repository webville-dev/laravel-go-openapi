# Changelog

All notable changes to this module are listed here. Versions follow
[semantic versioning](https://semver.org); before v1, a minor version can
change the API.

A change to the generated document, for the same application, counts as a
change here too: an application that runs `openapi:generate --check` in CI
sees it as a stale document after an upgrade.

## v0.1.0 — unreleased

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
