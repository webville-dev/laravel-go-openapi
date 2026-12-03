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
cp .env.example .env
go run . key:generate
go run . migrate                   # create storage/database.sqlite
go run . serve                     # the docs are at /docs/api
go run . openapi:generate          # write docs/openapi.json
go run . openapi:generate --check  # fail if docs/openapi.json is stale
```

The database is SQLite, in `storage/database.sqlite`, and the tests use one
in memory, so nothing needs to be installed. `openapi:generate` needs only
the source.

## License

The starter kit's code is Laravel's, under the MIT license in
`LICENSE.md`.
