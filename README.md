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

Status: draft. The libraries are not written yet.
