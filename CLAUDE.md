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
- Merging is releasing. A merge that changes what a module or an npm package ships is
  released once CI passes on `main`: one version for all of them, as the tags `v…` and
  `adapters/<name>/v…`, a GitHub release and the npm packages. A release cannot be undone.
- A pull request's title decides the version: `feat` or a breaking change (`!`) is a minor
  one, anything else a patch. The `version` in each `package.json` stays `0.0.0`, and the
  release sets it, with `mayi-react` asking for the `mayi` it is released with.
- npm trusts `publish.yml` in the `npm` environment, so there is no token, and renaming
  either stops releases. A new package's first version is published by hand, because npm
  trusts nothing for a package it does not have.
- An adapter's `replace` of the root module is for work here: a module that requires the
  adapter does not see it. So the release tags the adapter on a commit of its own, off
  `main`, that requires the root's new version.
