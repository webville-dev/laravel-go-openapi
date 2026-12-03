# Agent instructions

- Read `CONTRIBUTING.md` before changing code; follow its decisions over habits from other projects.
- Change larger than a fix → describe what you will build, and what the document or API will look like, before building it.
- Keep to the task; report or separately commit a bug you find along the way.

## Generator

- Before changing what the generator emits, read the README's "What is read from the code", "Directives" and "Warnings".
- Source doesn't say it → leave it out and report it with `g.warn`; use `g.note` when the only fix is renaming a Go type. Never fill a gap with a plausible value.
- A fact could come from a directive or from reading more source → read the source.
- Build document objects with `internal/spec`'s ordered maps; output depends only on the source and the resolved `Options`.
- Touching schema code → keep the client-generator shapes listed in `CONTRIBUTING.md`.
- New recursive walk → add a cycle guard meaning "already inside", with no depth limit. AST type assertions → comma-ok and `ast.Unparen`.
- Fix a crash in the walk that caused it; leave the `recover` in `Generate` as it is.

## Options and errors

- New setting → an `Options` field, defaulted in `Options.withDefaults()` and documented on the field. Read no new environment variables.
- Return errors that start with `openapi:` and say what was being done; wrap with `%w` when a caller can match the cause. Never `panic`, `log.Fatal` or `os.Exit`.
- `--check` or `--strict` refusing → return `*console.ExitError` with code 1, not an ordinary error.

## Tests

- Bug fix → write the test first, run it and see it fail, then fix and see it pass.
- Fixture test → call `Fixture(t, name)` first, before any deferred `recover`.
- Stack-overflow regression → add a case to the child-process pattern in `cycles_test.go`.
- First goroutine or `t.Parallel` → add `-race` back to the Makefile's test targets.
- Output changed on purpose → `make golden`, then explain every changed line; a changed document gets a CHANGELOG entry. Example's document → `make generate`.
- Touched `regex.go` or the union parser → `make fuzz`.
- Test reads a checked-out file or an OS error → it must pass on Windows too: no `\n`-anchored matches, and compare errors with what the system's own call returns.
- Settle "does this crash" and "is this fixed" by running a reproduction, not by reading.

## Docs UIs

- UI version bump → change the version in the `Makefile`, run `make ui/update`, then `make ui/check`. Never edit `swaggerui/`, `scalarui/`'s files or the version constants in `docs.go` by hand.
- New setting on a docs page → a `data-` attribute that `init.js` reads. Never an inline `<script>` or `<style>`.

## Commands

- While iterating → `go test` scoped to the package or test you changed. When done → `make audit`.
- Run lint and vulnerability tools through the Makefile. `example/` and `tools/` are separate modules: run Go commands from the module you mean.
- New Go version → change the `toolchain` line in all three `go.mod` files together; raise the `go` line only when the code or `go.laravel.com` requires it.
- Raise a requirement in the root `go.mod` only when the code needs the newer version; `make test/latest` covers newer `go.laravel.com` releases.

## Repository

- Keep notes, scratch files, databases and `.env` files out of git; every tracked root file ships in a permanent module zip.
- Behaviour change → update the README in the same commit. One commit per fix, its subject one sentence saying what the code now does.
- Never move or delete a tag, or rewrite `main`; a bad release is retracted in a higher version.
- Finish by saying what you ran and what you didn't.
