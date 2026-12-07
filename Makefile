# Commands for working on the package. CI runs `make audit`.
#
# golangci-lint and govulncheck are pinned in tools/go.mod, and the Go
# toolchain by the toolchain line in go.mod, so these need only Go and make.

TOOL := go tool -modfile=$(CURDIR)/tools/go.mod
FUZZTIME ?= 1m

# The versions of the docs UIs, which make ui/update writes to the swaggerui
# and scalarui packages and to docs.go. Raise them here and nowhere else.
SWAGGER_UI_VERSION := 5.36.0
SCALAR_VERSION := 1.86.1
UIUPDATE := go run ./uiupdate -swagger-ui $(SWAGGER_UI_VERSION) -scalar $(SCALAR_VERSION)

## help: print this help message
.PHONY: help
help:
	@echo 'Usage:'
	@sed -n 's/^##//p' $(MAKEFILE_LIST) | column -t -s ':' | sed -e 's/^/ /'

# ==================================================================================== #
# QUALITY CONTROL
# ==================================================================================== #

## audit: run every check CI runs, on the package and the example
.PHONY: audit
audit: audit/package audit/example vuln

## audit/package: verify, tidy, format, vet, test and lint the package
.PHONY: audit/package
audit/package:
	go mod verify
	go mod tidy -diff
	cd tools && go mod tidy -diff
	@unformatted=$$(git ls-files -z '*.go' | xargs -0 gofmt -l); \
		if [ -n "$$unformatted" ]; then echo "gofmt:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	cd tools && go vet ./...
	go test -count=1 -coverpkg=./... ./...
	go test -count=1 -gcflags='-N -l' ./internal/generator -run '^TestClosureNamingMatchesActiveGoCompiler$$'
	$(TOOL) golangci-lint run ./...
	cd tools && $(TOOL) golangci-lint run ./...

## audit/example: tidy, vet and lint the example, and check its document is up to date
.PHONY: audit/example
audit/example:
	cd example && go mod tidy -diff
	cd example && go vet ./...
	cd example && $(TOOL) golangci-lint run ./...
	@$(MAKE) --no-print-directory generate/check

## generate/check: check the example's committed document is what the generator writes now
.PHONY: generate/check
generate/check:
	cd example && go run . openapi:generate --check --strict

## vuln: check the package's dependencies for known vulnerabilities
.PHONY: vuln
vuln:
	$(TOOL) govulncheck ./...

## test: run the tests
.PHONY: test
test:
	go test -count=1 ./...

## test/example: run the example's tests, which check the document against the running API
.PHONY: test/example
test/example:
	cd example && go test -count=1 ./...

## test/latest: run the tests against the newest go.laravel.com, in a copy of the tracked files
.PHONY: test/latest
test/latest:
	@copy=$$(mktemp -d) && trap 'rm -rf "$$copy"' EXIT && \
		git ls-files -z | tar --null -T - -cf - | tar -xf - -C "$$copy" && \
		for module in . internal/generator/testdata/app internal/generator/testdata/misuse; do \
			(cd "$$copy/$$module" && go get go.laravel.com@latest && go mod tidy) || exit 1; \
		done && \
		cd "$$copy" && go list -m go.laravel.com && go test -count=1 ./...

## test/cover: run the tests and open a coverage report
.PHONY: test/cover
test/cover:
	go test -count=1 -coverpkg=./... -coverprofile=$${TMPDIR:-/tmp}/coverage.out ./...
	go tool cover -html=$${TMPDIR:-/tmp}/coverage.out

## lint: run golangci-lint on the package and the example
.PHONY: lint
lint:
	$(TOOL) golangci-lint run ./...
	cd tools && $(TOOL) golangci-lint run ./...
	cd example && $(TOOL) golangci-lint run ./...

## ui/check: check the docs UIs' files are what make ui/update writes now, which needs the network
.PHONY: ui/check
ui/check:
	@copy=$$(mktemp -d) && trap 'rm -rf "$$copy"' EXIT && \
		git ls-files -z | tar --null -T - -cf - | tar -xf - -C "$$copy" && \
		(cd tools && $(UIUPDATE) -root "$$copy") && \
		diff -r "$$copy/swaggerui" swaggerui && \
		diff -r "$$copy/scalarui" scalarui && \
		diff "$$copy/docs.go" docs.go && \
		echo "the docs UIs are up to date"

## fuzz: search for new fuzz inputs, FUZZTIME (default 1m) per target
.PHONY: fuzz
fuzz:
	go test ./internal/generator -run '^$$' -fuzz '^FuzzECMAPattern$$' -fuzztime $(FUZZTIME)
	go test ./internal/generator -run '^$$' -fuzz '^FuzzSplitMembers$$' -fuzztime $(FUZZTIME)

# ==================================================================================== #
# DEVELOPMENT
# ==================================================================================== #

## tidy: tidy every module and format the Go files
.PHONY: tidy
tidy:
	go mod tidy
	cd tools && go mod tidy
	cd example && go mod tidy
	git ls-files -z '*.go' | xargs -0 gofmt -w

## golden: rewrite the generator's golden files with what it writes now
.PHONY: golden
golden:
	go test ./internal/generator -update

## ui/update: download the docs UIs at SWAGGER_UI_VERSION and SCALAR_VERSION into swaggerui and scalarui
.PHONY: ui/update
ui/update:
	cd tools && $(UIUPDATE) -root "$(CURDIR)"

## generate: write the example's document
.PHONY: generate
generate:
	cd example && go run . openapi:generate

# ==================================================================================== #
# RELEASE
# ==================================================================================== #

# The release workflow runs these when a tag is pushed. VERSION is the tag,
# such as v0.2.0.
MODULE = $(shell go list -m)

## release/notes: print the CHANGELOG section of VERSION, the GitHub release's notes
.PHONY: release/notes
release/notes:
	@test -n "$(VERSION)" || { echo "set VERSION, such as VERSION=v0.2.0" >&2; exit 1; }
	@notes=$$(awk -v heading="## $(VERSION) " ' \
		index($$0, "## ") == 1 { inside = index($$0, heading) == 1; next } \
		inside && !started && $$0 == "" { next } \
		inside { started = 1; print }' CHANGELOG.md); \
		if [ -z "$$notes" ]; then echo "CHANGELOG.md has no section for $(VERSION)" >&2; exit 1; fi; \
		printf '%s\n' "$$notes"

# PROXY_WAIT is how many seconds release/proxy waits before each of its three
# asks. The proxy can remember a miss for hours, so the first ask waits
# until the tag has surely reached it, and the next ones are few. Set it to
# 0 when running release/proxy by hand, later, for a version already out.
PROXY_WAIT ?= 300

## release/proxy: wait until proxy.golang.org serves VERSION, as a new user fetches it, list its module zip, and ask pkg.go.dev to show it
.PHONY: release/proxy
release/proxy:
	@test -n "$(VERSION)" || { echo "set VERSION, such as VERSION=v0.2.0" >&2; exit 1; }
	@cache=$$(mktemp -d) && trap 'rm -rf "$$cache"' EXIT && \
		for attempt in 1 2 3; do \
			echo "asking proxy.golang.org for $(MODULE)@$(VERSION) in $(PROXY_WAIT)s (attempt $$attempt of 3)"; \
			sleep $(PROXY_WAIT); \
			if info=$$(cd "$$cache" && GOMODCACHE="$$cache/mod" GOFLAGS=-modcacherw GOPROXY=https://proxy.golang.org \
				go mod download -json $(MODULE)@$(VERSION) 2>/dev/null); then \
				zip=$$(printf '%s' "$$info" | sed -n 's/^[[:space:]]*"Zip": "\(.*\)",$$/\1/p'); \
				echo "proxy.golang.org serves $(MODULE)@$(VERSION), checked against sum.golang.org:"; \
				unzip -l "$$zip" | sed 's|$(MODULE)@$(VERSION)/||'; \
				echo "asking pkg.go.dev to show it now, instead of when it next reads the proxy's index"; \
				curl -fsS -X POST -o /dev/null "https://pkg.go.dev/fetch/$(MODULE)@$(VERSION)" || \
					echo "pkg.go.dev didn't take the request; it shows the version once it reads the index" >&2; \
				exit 0; \
			fi; \
			error=$$(printf '%s' "$$info" | sed -n 's/^[[:space:]]*"Error": "\(.*\)",\{0,1\}$$/\1/p'); \
			echo "proxy.golang.org: $${error:-no answer}" >&2; \
		done; \
		echo "proxy.golang.org doesn't serve $(MODULE)@$(VERSION) yet. It may remember the miss for hours, so don't keep asking: run make release/proxy VERSION=$(VERSION) PROXY_WAIT=0 again in a few hours." >&2; exit 1
