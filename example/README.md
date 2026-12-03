# Example application

A Laravel Go application, built from the starter kit, that uses the
package. Its API, in `routes/api.go`, covers what the generator reads:
route model binding, form structs with `Rules()`, token authentication,
a paginated list, and a file upload. The document it generates is committed
in `docs/openapi.json`.

`go.mod` replaces the package with the checkout above, so the example
always runs against the code beside it.

## Run it

```sh
go run . openapi:generate          # write docs/openapi.json
go run . openapi:generate --check  # fail if docs/openapi.json is stale
go run . serve                     # the docs are at /docs/api
```

`serve` and the tests need Postgres, at `DATABASE_URL` in `.env` (copy
`.env.example`). `openapi:generate` needs only the source.

## License

The starter kit's code is Laravel's, under the MIT license in
`LICENSE.md`.
