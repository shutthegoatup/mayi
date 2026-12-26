# mayi

A standard and libraries for asking whether a person may do something and, when not, why.
README.md says what is here; spec/README.md is the specification.

## Commands

- `go test ./...` reads the cases in `spec/cases` and reaches no network, database or port:
  safe beside other sessions.
- `cd spec && npm ci && npm run validate` checks the cases against the schemas: also safe.
- Lint as CI does: `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...`.

## Rules

- A change to what is decided or written starts in `spec/`: the prose, then a case, then
  the code that passes it.
- The root Go module uses the standard library only. Anything that needs a dependency is
  its own module.
- CI tags and publishes nothing. A release is made by hand, when asked for.
