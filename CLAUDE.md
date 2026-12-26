# mayi

Libraries for asking whether a person may do something and, when not, why.
README.md says what is here; spec/README.md is the specification.

## Commands

- `go test ./...` reads the cases in `spec/cases` and reaches no network, database or port:
  safe beside other sessions.
- Each directory in `adapters/` is a module of its own, which `./...` in the root does not
  reach: run `go test ./...` in it. Also safe.
- `cd spec && npm ci && npm run validate` checks the cases against the schemas: also safe.
- `cd js && npm ci && npm run typecheck && npm test && npm run build`: also safe.
- Lint as CI does: `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...`.

## Rules

- A change to what is decided or written starts in `spec/`: the prose, then a case, then
  the code that passes it.
- The root Go module uses the standard library only. Anything that needs a dependency is
  its own module.
- Nothing is tagged or published by a push or a merge. A release is made when asked for.
- The npm packages share one version. To publish it, start the `Publish npm packages`
  workflow on `main`: npm trusts it, so there is no token. A package's first version is
  published by hand, because npm trusts nothing for a package it does not have.
- An adapter's `replace` of the root module is for work here: a module that requires the
  adapter does not see it. So a release tags the root first, then makes each adapter
  require that version, then tags the adapter as `adapters/<name>/v…`.
