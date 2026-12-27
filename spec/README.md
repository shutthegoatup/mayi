# mayi 0.1

Status: draft.

mayi answers "may I?" for a person acting on a resource and, when the answer is no, gives
one coarse reason an app can switch on: the person's permission, the scope of the token they
lent, the tenant's billing standing, its plan, a quota, or a reason of the app's own. The app uses the reason to choose what to show: nothing, a payment
notice, an upsell, or a limit message. mayi decides; the app sells.

mayi is a profile of the [OpenID AuthZEN Authorization API 1.0][authzen]. Its API is
AuthZEN's, unchanged: a client that knows only AuthZEN can call a mayi decision point, and
a mayi client can call any AuthZEN decision point, whose denials it reads as plain
refusals (6.2). mayi adds:

- what `context` holds, which AuthZEN leaves to the implementation: five values of
  `reason`, four fact objects, and how an app adds its own (section 2);
- five [RFC 9457] problem types for a refused request, which AuthZEN does not cover
  (section 3);
- rules for a decision point whose caller is a browser, where AuthZEN assumes a trusted
  caller (section 4).

Feature flags are not part of mayi. An app checks a flag first, with
[OpenFeature](https://openfeature.dev), and does not ask mayi about a feature that is
switched off.

The key words "MUST", "MUST NOT", "SHOULD", "SHOULD NOT" and "MAY" are to be interpreted
as described in [BCP 14](https://www.rfc-editor.org/info/bcp14) when, and only when, they
appear in all capitals.

The JSON Schemas in [`schema/`](schema) and the cases in [`cases/`](cases) are part of
this specification. Where prose and a case disagree, that is a bug in the specification;
report it.

## Terms

- **Person**: who is asking. AuthZEN's `subject`.
- **Action**: what they want to do, named by the app, such as `members.invite`. AuthZEN's
  `action.name`.
- **Resource**: what they want to do it to, by `type` and `id`. AuthZEN's `resource`.
- **Tenant**: the account whose plan, limits and billing apply to a resource, such as an
  organisation or a studio.
- **Check**: one action on one resource by one person.
- **Catalogue**: the actions an app declares, with the features and limits they name
  (5.1).
- **Decision point**: what answers checks. AuthZEN's PDP.
- **Producer**: what makes a decision or writes a problem: a decision point, or an API
  refusing a request.
- **Reader**: a client that interprets a decision or a problem.
- **Name**: a string that is not empty.
- **Count**: an integer from 0 to 2^53 − 1, JMAP's `UnsignedInt` ([RFC 8620] §1.3). A
  producer writes it without a fraction or an exponent. A reader goes by its value: `5.0`
  is the count 5.

## 1. Asking

1.1. One check is an AuthZEN Access Evaluation request ([§6][authzen]): `subject`,
`action` and `resource`, all three required.

1.2. Several checks are one AuthZEN Access Evaluations request ([§7][authzen]). Sent
without `options`, it has AuthZEN's default semantic, `execute_all`: every check is
answered, in the order asked. A decision point MUST support it. AuthZEN's other two
semantics are optional, as the working group's [certification scenario][authzen-cert] has
it: a decision point MUST answer 400 to a semantic it does not support and MUST NOT fall
back to another.
A mayi client asks with the default, because section 6 reads an answer to every check.

1.3. Everything else is as AuthZEN says. In particular a request without a required
member is answered 400 (§10.1.1), a decision point returns the `X-Request-ID` it was sent
(§10.1.3), and both sides ignore members they do not know (§10.1.1). AuthZEN sets no limit
on the number of evaluations in a request, and neither does mayi: a decision point
protects itself as AuthZEN asks (§11.7), and how many checks a client sends at once is a
setting of the client.

```http
POST /access/v1/evaluations
{ "subject": { "type": "user", "id": "u_42" },
  "evaluations": [
    { "action": { "name": "custom_domain.set" }, "resource": { "type": "studio",  "id": "st_9" } },
    { "action": { "name": "members.invite" },    "resource": { "type": "studio",  "id": "st_9" } },
    { "action": { "name": "project.update" },    "resource": { "type": "project", "id": "p_7" } } ] }

200
{ "evaluations": [
    { "decision": false, "context": { "reason": "entitlement", "entitlement": { "feature": "custom_domain" } } },
    { "decision": false, "context": { "reason": "quota", "quota": { "name": "seats", "used": 5, "hardLimit": 5 } } },
    { "decision": true } ] }
```

## 2. Answering

Schema: [`decision.schema.json`](schema/decision.schema.json).

2.1. An answer is an AuthZEN Decision (§5.5). `{"decision": true}` allows. An allowed
decision MUST NOT carry `reason`, `error` or facts.

2.2. A refusal is `decision: false` with `context.reason`: the first of these that fails,
in this order. It MUST NOT carry `error`.

| Order | `reason` | Fails when | Facts |
| --- | --- | --- | --- |
| 1 | `permission` | the person may not do this to the resource | none |
| 2 | `scope` | the caller's token does not hold a scope the action needs | `scope.required` |
| 3 | `standing` | the tenant's billing standing blocks the action | `standing.stage` |
| 4 | `entitlement` | the tenant's plan does not include a feature the action needs | `entitlement.feature` |
| 5 | `quota` | a limit the action counts against is used up | `quota.name`, `quota.used`, `quota.hardLimit` |

The person comes first so that facts about a tenant reach only people who could otherwise
act. No producer may put another reason before it. Someone who may not invite members is told `permission`, and learns nothing about seats or
billing.

2.3. A refusal for `scope`, `standing`, `entitlement` or `quota` MUST carry the member of that name
with exactly the facts in the table, and MUST NOT carry the facts of another reason. A
refusal for `permission` MUST NOT carry facts.

- `scope.required` is the scope the token lacks, a `scope-token` of [RFC 6749] (§3.3).
- `standing.stage` is the name of the stage the tenant's billing is in, from the app's
  own policy, such as `read_only`.
- `entitlement.feature` is the name of the feature, and `quota.name` the name of the
  limit, as the catalogue has them.
- `quota.used` and `quota.hardLimit` are counts, named as in [RFC 9425].

2.4. A decision carries facts only. A producer MUST NOT add a price, a plan to move to, a
URL or message copy, in a fact object or beside it. The app turns the reason into a page
in its own words.

2.5. A decision point MUST NOT reveal whether a resource exists. One it cannot find is
answered as one the person has no permission on: `permission`, or no answer (2.6) while the
decision point cannot tell what people are permitted.

2.6. **No answer.** When a decision point cannot answer a check, it MUST answer that check
`decision: false` with a `context.error` object and no `reason` or facts, as AuthZEN's
example of an evaluation that failed does (§7.2.1). Section 5 says when: an action that is
not in the catalogue, an action asked on another type of resource than it declares, a
missing input, and a block the producer does not know. mayi defines no members of `error`.
No answer for one check MUST NOT fail the others in the request.

2.7. **An app's own reasons.** An app MAY refuse for reasons this section does not define,
such as a sign-in that is too old. For each it chooses:

- a name, a letter followed by letters, digits and `_`, which is none of the five and none
  of the names a decision, a problem or a component already uses: `allowed`, `children`,
  `context`, `decision`, `detail`, `do`, `error`, `instance`, `key`, `metadata`, `on`,
  `reason`, `ref`, `status`, `title` and `type`;
- its facts, an object held in the member of that name, or none;
- its place in the order, and that of whichever of the other four the app uses. `permission`
  is always first.

An app describes its reasons where it describes its API, such as an OpenAPI document. 2.3
to 2.6 apply to them as to the five.

```json
{ "decision": false, "context": { "reason": "permission" } }
{ "decision": false, "context": { "reason": "standing", "standing": { "stage": "read_only" } } }
{ "decision": false, "context": { "error": { "message": "unknown action" } } }
```

## 3. Refusing a request

Schema: [`problem.schema.json`](schema/problem.schema.json).

3.1. An API that refuses a request because a check was refused answers with an [RFC 9457]
problem. It MUST carry `type`, `title` and `status`. Its `type` names the reason, and its
extension members are the reason's facts, exactly as in the decision.

| `type` | `title` | Extension member |
| --- | --- | --- |
| `https://shutthegoatup.com/mayi/problems/permission` | `Not permitted` | none |
| `https://shutthegoatup.com/mayi/problems/scope` | `Not in the token's scope` | `scope` |
| `https://shutthegoatup.com/mayi/problems/standing` | `Billing standing does not allow this` | `standing` |
| `https://shutthegoatup.com/mayi/problems/entitlement` | `Not included in the plan` | `entitlement` |
| `https://shutthegoatup.com/mayi/problems/quota` | `Limit reached` | `quota` |

3.2. The response status and the `status` member MUST be 403, for every reason: the server
"understood the request but refuses to fulfill it" ([RFC 9110 §15.5.4][rfc9110-403]). 402
is "reserved for future use" ([§15.5.3][rfc9110-402]).

3.3. `title` is the fixed label of the type. A producer MUST NOT write `detail` on mayi's
behalf. The app MAY set `detail` and `instance`, in its own words and language.

3.4. The type URIs are identifiers. A reader compares them as strings and does not fetch
them. [RFC 9457] asks that an `https` type lead to its documentation, and these are to
lead here before 0.1 is released.

3.5. An API MAY keep a problem type of its own for a permission refusal, and MAY answer
404 to hide a resource, as it always has. `permission` exists so that every refusal can be
written the same way.

3.6. A refusal for `scope` SHOULD carry the challenge of [RFC 6750] (§3.1), so that an OAuth
client that knows nothing of mayi can ask for the scope:
`WWW-Authenticate: Bearer error="insufficient_scope", scope="projects:write"`.

3.7. A reason of the app's own has a `type` and a `title` of the app's own. The `type` is an
absolute URI and MUST NOT start with `https://shutthegoatup.com/mayi/problems/`.

```http
POST /api/v1/studios/st_9/members

403
Content-Type: application/problem+json
{ "type": "https://shutthegoatup.com/mayi/problems/quota",
  "title": "Limit reached",
  "status": 403,
  "quota": { "name": "seats", "used": 5, "hardLimit": 5 } }
```

## 4. A decision point a browser calls

AuthZEN describes a trusted enforcement point calling a decision point. When the caller is
the person's own browser or app, the decision point is the only trusted party.

4.1. It MUST take the person from the authenticated session. The request still carries
`subject`, as AuthZEN requires, and a client sends its own. The decision point MUST
reject, with 403, a request in which any `subject` is another person, whether it stands
for the whole request or for one evaluation. A request that is also malformed is answered
400.

4.2. It MUST work out which tenant a resource belongs to. Nothing in the request selects
the tenant.

4.3. It MUST decide from what the server knows. `properties` and `context` in a request
MUST NOT change a decision: a client could send whatever earns a yes.

4.4. It MUST answer only actions in its catalogue, each on the type of resource the action
declares. Anything else has no answer (2.6).

4.5. Decisions sent to a client are advice on what to show. The server MUST decide again
on every request it serves.

## 5. Deciding

How a producer reaches a decision from what it knows, which it MUST do as this section
says. The inputs are values; where they come from is the app's business.

5.1. An action is declared with a `name`, the `resource` type it acts on, an `access`, and
optionally a `scope` a token must hold for it, a `feature` it needs and a `limit` it counts
against. No two actions in a
catalogue share a name. `access` is one of:

- `read`: leaves data as it was;
- `write`: changes the tenant's data;
- `change`: takes out or changes a plan or subscription;
- `exempt`: never blocked by standing. Paying, updating a card and cancelling are how a
  tenant gets out of a standing. An exempt action still needs its feature and counts
  against its limit.

5.2. The inputs to a check are:

- `permitted`: whether the person may do the action to the resource. It comes from the
  app's own roles or from an engine such as OpenFGA, and is `false` for a resource that
  cannot be found (2.5). While whatever it comes from cannot answer, it is missing, and
  for a resource that cannot be found as for any other. mayi defines no permission model.
- `scopes`: the scopes the caller's token holds, or `null` for a caller whose access no token
  limits, such as a person signed in to the app itself.
- `standing`: the `stage` the tenant's billing is in, and `blocks`, what it blocks now. A
  tenant in good standing has a stage and no blocks.
- `features`: the features the tenant's plan includes.
- `limits`: for each limit, `used` and, if it has a cap, `hardLimit`.

5.3. A check for an action that is not in the catalogue, or on another type of resource
than the action declares, has no answer (2.6), whatever the inputs. For any other check a
producer takes these steps in order and stops at the first that settles it:

1. `permitted` is `false`: refuse with `permission`.
2. The action needs a `scope`, and `scopes` is a list that does not hold it: refuse with
   `scope`, naming the scope.
3. The action is not `exempt`, and `blocks` holds a block that refuses its `access` (5.5):
   refuse with `standing`, giving the `stage`.
4. The action needs a `feature` that is not in `features`: refuse with `entitlement`,
   naming the feature.
5. The action counts against a `limit` that has a `hardLimit`, and `used ≥ hardLimit`:
   refuse with `quota`, naming the limit and giving its `used` and `hardLimit`.

Otherwise the check is allowed. An app with reasons of its own takes a step for each, in the
order it chose (2.7), and one that leaves out any of steps 2 to 5 has no action that needs it.

A limit with no `hardLimit` never refuses, and one whose
`hardLimit` is 0 always does. A tenant at or over its limit, as after a downgrade, cannot
add more.

5.4. If the input a step needs is missing, the check has no answer (2.6). The steps before
it still apply: a person who is not permitted is refused with `permission` whatever else is
missing. Step 1 needs `permitted`; step 2 needs `scopes` if the action needs a scope;
step 3 needs `standing` unless the action is `exempt`; step 4 needs `features` if the action
needs a feature; step 5 needs the limit's entry in `limits` if the action counts against one.

5.5. What each block refuses:

| Block | Refuses |
| --- | --- |
| `writes` | `write` |
| `entitlement` | `read`, `write` |
| `change` | `change` |
| `billing` | nothing: charges stop accruing, and access is unchanged |

The blocks are independent: `entitlement` alone leaves `change` allowed, so a tenant whose
subscription has ended can take out another. A block the producer does not know might
refuse anything. If a block it knows refuses the access, step 3 refuses as usual; if none
does, the check has no answer.

## 6. Reading

A reader MUST conclude as this section says.

6.1. A decision:

- allows if and only if it is an object whose `decision` is the JSON value `true`;
- otherwise has no answer if it is not an object with a boolean `decision`, or if its
  `context` has an `error` that is an object;
- otherwise refuses. The reason is `context.reason` if that is one of the five and its
  facts are well formed: the member of its name is an object holding the names and counts
  of 2.3. `permission` has no facts. If not, the refusal is plain: the reader knows only that
  the answer is no.

A reader keeps the reason and its facts as 2.3 lists them, and ignores every other member.

A reader MAY be told an app's own reasons (2.7), by name and problem `type`. It then reads
each as a reason too, with the object in the member of its name, if there is one, as its
facts. It takes those facts as they were sent.

6.2. A reader MUST NOT treat a plain refusal as `scope`, `standing`, `entitlement` or
`quota`. It knows of nothing to ask for, pay for, buy or free up. A deny from an AuthZEN decision point that
does not know mayi reads as a plain refusal.

6.3. An Evaluations response is read item by item, in the order asked. If `evaluations` is
not an array of as many items as were asked, every check has no answer.

6.4. A problem is a mayi refusal if it is an object whose `type` is one of the five in
3.1, or of an app's own reason it was told. It is read as that reason, with the extension members as its facts, and as a plain
refusal if they are not well formed. Any other `type` that starts with
`https://shutthegoatup.com/mayi/problems/` is a plain refusal: a reason this reader does
not know yet. Any other problem is not mayi's, and the reader leaves it to its caller. The
status and the title are not consulted.

6.5. No answer is neither yes nor no. A client chooses whether to show or hide what it has
no answer for; each app decides that once and writes it down. What a client shows is not
access (4.5). A server MUST NOT serve a request it has no answer for: AuthZEN's decisions
"default to closed" (§7.2.1). It fails the request with an error of its own and not with
one of the problems of section 3, which would say that the answer is no.

## 7. Conformance

[`cases/`](cases) holds language-neutral cases, each file validated by
[`cases.schema.json`](schema/cases.schema.json).

- A `decide` case gives the catalogue, what was asked and the inputs of 5.2. It expects
  the `decision` a producer MUST return and, for a refusal, the `problem` that refuses a
  request for it (3.5 lets an API answer `permission` in its own way instead). Both are compared
  as JSON values, on the members this specification defines: any other, such as a
  problem's `detail`, is left out. For no answer, the content of `error` is not compared.
- A `read` case gives a decision, an Evaluations response to a number of `checks`, or a
  problem, and what a reader MUST conclude: `allowed`; `refused`, with the reason and its
  facts, or with neither for a plain refusal; `no_answer`; or, for a problem that is not
  mayi's, `not_mayi`. The reader is told of no reasons beyond the five.
- A `request` case gives the session's person and a request, and the status a decision
  point a browser calls MUST answer: 200 when it answers the checks, 400 or 403 when it
  rejects the request.

Producers MUST pass every `decide` case. Readers MUST pass every `read` case. A decision
point a browser calls MUST pass every `request` case. A change to this specification lands
with the cases that show it.

What a decision point takes from AuthZEN is tested by the AuthZEN working group's
[certification scenario][authzen-cert], at its Basic Core and Batch Core levels. That
scenario asks about several people, so it is run with a trusted caller, without the rules
of section 4.

## 8. Versioning

The version is `MAJOR.MINOR`. A minor version may add reasons, facts and cases: readers
already treat a reason they do not know as a plain refusal, and ignore members they do not
know. A major version may change what a defined member means. Each schema's `$id` carries
the version. The problem type URIs carry none.

## Where the names come from

- [AuthZEN 1.0][authzen]: the request and the decision. AuthZEN leaves `context` to the
  implementation. Its examples carry a `reason` there ("MAY provide a reason code in the
  context", §7.1.2.1) and an `error` for an evaluation that failed (§7.2.1); mayi fixes
  what both hold. The working group's draft
  [Access Request and Approval Profile][authzen-arap] defines `context.reason` the same
  way: a machine-readable reason code for a denial, informational when it is not
  recognised.
- [RFC 9457] and [RFC 9110]: the problem and its status.
- [RFC 6749] and [RFC 6750]: the scope and its challenge.
- [RFC 9425]: `name`, `used` and `hardLimit`. [RFC 8620]: the range of a count.
- [Kill Bill's blocking states][killbill]: the blocks `entitlement`, `change` and
  `billing`. `writes` is mayi's.

The five reasons, their order and the four fact objects are mayi's own.

[authzen]: https://openid.net/specs/authorization-api-1_0.html
[authzen-cert]: https://github.com/openid/authzen/blob/7a205fd2c7be7c977db524bfe79175529002d88a/certification/authorization-api-1_0-scenario.md
[authzen-arap]: https://github.com/openid/authzen/blob/83147c0009a4a609ad11ea5c1077ff86291eef86/profiles/authzen-access-request-approval/authzen-access-request-approval-profile-1_0.md
[RFC 6749]: https://www.rfc-editor.org/rfc/rfc6749
[RFC 6750]: https://www.rfc-editor.org/rfc/rfc6750
[RFC 9457]: https://www.rfc-editor.org/rfc/rfc9457
[RFC 9110]: https://www.rfc-editor.org/rfc/rfc9110
[rfc9110-403]: https://www.rfc-editor.org/rfc/rfc9110#section-15.5.4
[rfc9110-402]: https://www.rfc-editor.org/rfc/rfc9110#section-15.5.3
[RFC 9425]: https://www.rfc-editor.org/rfc/rfc9425
[RFC 8620]: https://www.rfc-editor.org/rfc/rfc8620
[killbill]: https://github.com/killbill/killbill-api/blob/master/src/main/java/org/killbill/billing/entitlement/api/BlockingState.java
