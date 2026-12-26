# mayi

May I? A standard and libraries for asking whether a person may do something and, when the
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
- The Go module, `github.com/shutthegoatup/mayi`: a catalogue of an app's actions, the rule
  that decides a check (`mayi.Decide`), and package `problem`, which refuses a request with
  the answer. It uses the standard library only.

Status: draft, with no release. The Go module passes the specification's `decide` cases;
serving decisions to clients, and the TypeScript libraries, are not written yet.
