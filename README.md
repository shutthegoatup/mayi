# mayi

May I? Libraries for asking whether a person may do something and, when the
answer is no, why: their role, the tenant's billing standing, its plan, or a quota. The
engine decides; the app sells.

mayi is a profile of the [OpenID AuthZEN Authorization API 1.0](https://openid.net/specs/authorization-api-1_0.html).
It adds four values of `context.reason`, three small fact objects, and four
[RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem types.

```json
{ "decision": false,
  "context": { "reason": "quota", "quota": { "name": "seats", "used": 5, "hardLimit": 5 } } }
```

- [The specification](spec/README.md), with its JSON Schemas and conformance cases.
- The Go module, `github.com/shutthegoatup/mayi`, which uses the standard library only:
  - a catalogue of an app's actions, and the rule that decides a check (`mayi.Decide`);
  - a writer of that catalogue for TypeScript (`Catalogue.WriteTypeScript`), so that a
    client's action names are its server's;
  - a checker (`mayi.New`) that answers one check or many from the app's own sources,
    asking each source once for each tenant however many checks there are;
  - package `overdue`, which works out a tenant's billing standing from how long it has
    owed: stages after an unpaid due date, and waivers that end;
  - package `authzen`, which serves the checker at AuthZEN's two evaluation endpoints and
    its metadata document;
  - package `problem`, which refuses a request with the answer.
- Adapters in `adapters/`, each a Go module of its own:
  - `openfga` asks an [OpenFGA](https://openfga.dev) model who is permitted, for
    permissions that follow a hierarchy. OpenFGA can run inside the app's process.
- TypeScript packages in `js/`:
  - [`@shutthegoatup/mayi`](js/packages/mayi/README.md) asks a server many checks in one
    request and reads its answers and refusals;
  - [`@shutthegoatup/mayi-react`](js/packages/mayi-react/README.md) shows part of a page
    if the person may do something, and otherwise why not: `<MayI>` and `useMayI`.

Status: before 1.0, a minor version may break what the last one did. The Go module passes the specification's `decide` and
`request` cases. Its tests also put the requests of the AuthZEN working group's
certification scenario (Basic Core, Batch Core and Discovery) to a server for trusted
callers, which answers them as the scenario expects; no certification harness has been
run. A server that a browser calls is stricter by design: it answers about the session's
person only. The TypeScript reader passes the specification's `read` cases.
