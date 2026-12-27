# mayi

May I? Libraries for asking whether a person may do something and, when the
answer is no, why: their permission, the scope of the token they lent, the tenant's billing
standing, its plan, a quota, or a reason of the app's own. The engine decides; the app sells.

mayi is a profile of the [OpenID AuthZEN Authorization API 1.0](https://openid.net/specs/authorization-api-1_0.html).
It adds five values of `context.reason`, four small fact objects, and five
[RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem types.

```json
{ "decision": false,
  "context": { "reason": "quota", "quota": { "name": "seats", "used": 5, "hardLimit": 5 } } }
```

- [The specification](spec/README.md), with its JSON Schemas and conformance cases.
- The Go module, `github.com/shutthegoatup/mayi`, which uses the standard library only:
  - a catalogue of an app's actions, and the rule that decides a check (`mayi.Decide`);
  - rules of the app's own (`mayi.Rule`), beside mayi's or in place of them, in the order the
    app chooses once the person is permitted;
  - a writer of that catalogue for TypeScript (`Catalogue.WriteTypeScript`), so that a
    client's action names are its server's;
  - a checker (`mayi.New`) that answers one check or many from the app's own sources,
    asking each source once for each tenant however many checks there are;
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

## An app's own reasons

A rule is a Go function with typed facts. This one is for actions that need a recent sign-in:

```go
var recentSignIn = &mayi.Rule[time.Duration, time.Time, struct{}]{
	Reason: "sign_in",
	Title:  "Sign in again",
	Type:   "https://app.example/problems/sign-in",
	Refuse: func(most time.Duration, at time.Time) (*struct{}, error) {
		if time.Since(at) <= most {
			return nil, nil
		}
		return &struct{}{}, nil
	},
}

var catalogue = mayi.NewCatalogue(mayi.RuleScope, recentSignIn, mayi.RuleStanding, mayi.RuleQuota)
var deleteStudio = catalogue.Action("studio.delete", "studio", mayi.Write, recentSignIn.Needs(10*time.Minute))

var checker = mayi.New(catalogue, sources, recentSignIn.BySubject(signedInAt))
```

The browser is told of it in [one line of TypeScript](js/packages/mayi/README.md#an-apps-own-reasons),
and `<MayI sign_in={…}>` then compiles. An app that describes its API with a schema can
generate the facts' types on both sides from that instead, and test that
`catalogue.Reasons()` are the schema's. mayi itself reads no schema and needs none.

Status: before 1.0, a minor version may break what the last one did. The Go module passes the specification's `decide` and
`request` cases. Its tests also put the requests of the AuthZEN working group's
certification scenario (Basic Core, Batch Core and Discovery) to a server for trusted
callers, which answers them as the scenario expects; no certification harness has been
run. A server that a browser calls is stricter by design: it answers about the session's
person only. The TypeScript reader passes the specification's `read` cases.
