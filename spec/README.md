# mayi 0.1

Status: draft.

mayi answers "may I?" for a person acting on a resource and, when the answer is no, gives
one coarse reason an app can switch on: the person's role, the tenant's billing standing,
its plan, or a quota. The app uses the reason to choose what to show: nothing, a payment
notice, an upsell, or a limit message. mayi decides; the app sells.

mayi is a profile of the [OpenID AuthZEN Authorization API 1.0][authzen]. Requests and
decisions are AuthZEN's, unchanged. mayi adds:

- four values of `context.reason` and three fact objects (section 2);
- four [RFC 9457] problem types for a refused request (section 3);
- rules for a decision point that a browser may call (section 4).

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
- **Decision point**: what answers checks. AuthZEN's PDP.
- **Reader**: a client that interprets a decision or a problem.

## 1. Asking

1.1. One check is an AuthZEN Access Evaluation request ([§6][authzen]): `subject`,
`action` and `resource`.

1.2. Several checks are one AuthZEN Access Evaluations request ([§7][authzen]). A decision
point MUST support the `execute_all` semantic and MUST answer in the order asked. It MUST
answer 400 to a semantic it does not support, and MUST NOT fall back to another.

1.3. A decision point MUST accept 100 evaluations in one request and MAY answer 400 to
more. A client MUST NOT send more than 100 in one request.

1.4. Everything else is as AuthZEN says. In particular a decision point returns the
`X-Request-ID` it was sent (§10.1.3), and both sides ignore members they do not know
(§10.1.1).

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
decision MUST NOT carry `reason`.

2.2. A refusal is `decision: false` with `context.reason`: the first of these that fails,
in this order.

| Order | `reason` | Fails when | Facts |
| --- | --- | --- | --- |
| 1 | `rbac` | the person may not do this to the resource | none |
| 2 | `standing` | the tenant's billing standing blocks the action | `standing.stage` |
| 3 | `entitlement` | the tenant's plan does not include a feature the action needs | `entitlement.feature` |
| 4 | `quota` | a limit the action counts against is used up | `quota.name`, `quota.used`, `quota.hardLimit` |

The person comes first so that facts about a tenant reach only people who could otherwise
act. Someone who may not invite members is told `rbac`, and learns nothing about seats or
billing.

2.3. A refusal for `standing`, `entitlement` or `quota` MUST carry the member of that name
with the facts in the table, and MUST NOT carry the facts of another reason.

- `standing.stage` is the name of the stage the tenant's billing is in, from the app's
  own policy, such as `read_only`.
- `entitlement.feature` and `quota.name` are names from the app's catalogue.
- `quota.used` and `quota.hardLimit` are integers from 0 to 2^53 − 1, named as in
  [RFC 9425].

2.4. A decision carries facts only. A producer MUST NOT add a price, a plan to move to, a
URL or message copy. The app turns the reason into a page in its own words.

2.5. A decision point MUST NOT reveal whether a resource exists. One it cannot find is
answered `rbac`.

2.6. **No answer.** When a decision point cannot answer a check, it MUST answer that check
`decision: false` with a `context.error` object and no `reason`, as AuthZEN does for an
evaluation that failed (§7.2.1). That covers an action it does not know, an action asked
on a type of resource it is not declared for, and an input it could not read. mayi defines
no members of `error`. No answer for one check MUST NOT fail the others in the request.

```json
{ "decision": false, "context": { "reason": "rbac" } }
{ "decision": false, "context": { "reason": "standing", "standing": { "stage": "read_only" } } }
{ "decision": false, "context": { "error": { "message": "unknown action" } } }
```

## 3. Refusing a request

Schema: [`problem.schema.json`](schema/problem.schema.json).

3.1. An API that refuses a request because a check was refused answers with an [RFC 9457]
problem. Its `type` names the reason, and its extension members are the reason's facts,
exactly as in the decision.

| `type` | `title` | Extension member |
| --- | --- | --- |
| `https://shutthegoatup.com/mayi/problems/rbac` | `Not permitted` | none |
| `https://shutthegoatup.com/mayi/problems/standing` | `Billing standing does not allow this` | `standing` |
| `https://shutthegoatup.com/mayi/problems/entitlement` | `Not included in the plan` | `entitlement` |
| `https://shutthegoatup.com/mayi/problems/quota` | `Limit reached` | `quota` |

3.2. The response status and the `status` member MUST be 403, for all four: the server
"understood the request but refuses to fulfill it" ([RFC 9110 §15.5.4][rfc9110-403]). 402
is "reserved for future use" ([§15.5.3][rfc9110-402]).

3.3. `title` is the fixed label of the type. A producer MUST NOT write `detail` on mayi's
behalf. The app MAY set `detail` and `instance`, in its own words and language.

3.4. The type URIs are identifiers. They need not resolve, and a reader compares them as
strings.

3.5. An API MAY keep a problem type of its own for a permission refusal, and MAY answer
404 to hide a resource, as it always has. `rbac` exists so that every refusal can be
written the same way.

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

4.1. It MUST take the person from the authenticated session. It MUST reject, with 403, a
request that names any other `subject`, whether for the whole request or for one
evaluation.

4.2. It MUST work out which tenant a resource belongs to. Nothing in the request selects
the tenant.

4.3. It MUST decide from what the server knows. `properties` and `context` in a request
MUST NOT change a decision: a client could send whatever earns a yes.

4.4. It MUST answer only actions in its catalogue, each on the type of resource the action
declares. Anything else has no answer (2.6).

4.5. It MUST answer 400 to any semantic but `execute_all` (1.2). The others stop early,
and a reader that is sent fewer answers than it asked for has none (6.3).

4.6. Decisions sent to a client are advice on what to show. The server MUST decide again
on every request it serves.

## 5. Deciding

How a producer reaches a decision from what it knows. The inputs are values; where they
come from is the app's business.

5.1. An action is declared with a `name`, the `resource` type it acts on, an `access`, and
optionally a `feature` it needs and a `limit` it counts against. `access` is one of:

- `read`: leaves data as it was;
- `write`: changes the tenant's data;
- `change`: takes out or changes a plan or subscription;
- `exempt`: never blocked by standing. Paying, updating a card and cancelling are how a
  tenant gets out of a standing.

5.2. The inputs to a check are:

- `permitted`: whether the person may do the action to the resource. It comes from the
  app's own roles or from an engine such as OpenFGA. mayi defines no permission model.
- `standing`: the `stage` the tenant's billing is in, and `blocks`, what it blocks now.
- `features`: the features the tenant's plan includes.
- `limits`: for each limit, `used` and, if there is one, `hardLimit`.

5.3. A producer takes these steps in order and stops at the first that settles the check:

1. `permitted` is `false`: refuse with `rbac`.
2. `blocks` holds a block that refuses the action's `access`: refuse with `standing`.
3. The action needs a `feature` that is not in `features`: refuse with `entitlement`.
4. The action counts against a `limit` that has a `hardLimit`, and `used ≥ hardLimit`:
   refuse with `quota`.

Otherwise the check is allowed. A limit with no `hardLimit` never refuses. A tenant at or
over its limit, as after a downgrade, cannot add more.

5.4. If the input a step needs is missing, the check has no answer (2.6). The steps before
it still apply: a person who is not permitted is refused with `rbac` whatever else is
missing. Step 2 needs `standing` unless the action is `exempt`; step 3 needs `features` if
the action needs a feature; step 4 needs the limit's entry if the action counts against
one.

5.5. What each block refuses:

| Block | Refuses |
| --- | --- |
| `writes` | `write` |
| `entitlement` | `read`, `write` |
| `change` | `change` |
| `billing` | nothing: charges stop accruing, and access is unchanged |

The blocks are independent: `entitlement` alone leaves `change` allowed, so a tenant whose
subscription has ended can take out another. A producer that meets a block it does not
know has no answer for the check.

## 6. Reading

A reader MUST conclude as the `read` cases say. In short:

6.1. A decision:

- allows if and only if `decision` is the JSON value `true`;
- otherwise has no answer if it is not an object with a boolean `decision`, or if its
  `context` has an `error` that is not null;
- otherwise refuses. The reason is `context.reason` if that is one of the four and its
  facts are present and well formed. If not, the refusal is plain: the reader knows only
  that the answer is no.

6.2. A reader MUST NOT treat a plain refusal as `standing`, `entitlement` or `quota`. It
knows of nothing to pay for, buy or free up. A deny from an AuthZEN decision point that
does not know mayi reads as a plain refusal.

6.3. An Evaluations response is read item by item, in the order asked. If `evaluations` is
not an array of as many items as were asked, every check has no answer.

6.4. A problem is a mayi refusal if its `type` is one of the four in 3.1. It is read as
that reason, with the extension members as its facts, and as a plain refusal if they are
missing or malformed. Any other `type` that starts with
`https://shutthegoatup.com/mayi/problems/` is a plain refusal: a reason this reader does
not know yet. Any other problem is not mayi's, and the reader leaves it to its caller. The
status is not consulted.

6.5. No answer is neither yes nor no, and mayi does not decide what it means. A client
chooses whether to show or hide what it has no answer for, and a server chooses whether to
serve or fail. Each app decides once and writes it down.

## 7. Conformance

[`cases/`](cases) holds language-neutral cases, each file validated by
[`cases.schema.json`](schema/cases.schema.json).

- A `decide` case gives the catalogue, what was asked and the inputs of 5.2. It expects
  the `decision` a producer MUST return and, for a refusal, the `problem` it MUST write.
  Both are compared as JSON values. For no answer, the content of `error` is not compared.
- A `read` case gives a decision, an Evaluations response or a problem, and what a reader
  MUST conclude.
- A `reject` case gives the session's person and a request, and the status a decision
  point a browser calls MUST answer.

Producers MUST pass every `decide` case. Readers MUST pass every `read` case. A decision
point a browser calls MUST pass every `reject` case. A change to this specification lands
with the cases that show it.

## 8. Versioning

The version is `MAJOR.MINOR`. A minor version may add reasons, facts and cases: readers
already treat a reason they do not know as a plain refusal, and ignore members they do not
know. A major version may change what a defined member means. Each schema's `$id` carries
the version. The problem type URIs carry none.

## Where the names come from

- [AuthZEN 1.0][authzen]: the request, the decision, `context.reason` ("MAY provide a
  reason code in the context", §7.1.2.1) and `context.error` (§7.2.1).
- [RFC 9457] and [RFC 9110]: the problem and its status.
- [RFC 9425]: `name`, `used` and `hardLimit`.
- [Kill Bill's blocking states][killbill]: the blocks `entitlement`, `change` and
  `billing`. `writes` is mayi's.

The four reasons, their order and the three fact objects are mayi's own.

[authzen]: https://openid.net/specs/authorization-api-1_0.html
[RFC 9457]: https://www.rfc-editor.org/rfc/rfc9457
[RFC 9110]: https://www.rfc-editor.org/rfc/rfc9110
[rfc9110-403]: https://www.rfc-editor.org/rfc/rfc9110#section-15.5.4
[rfc9110-402]: https://www.rfc-editor.org/rfc/rfc9110#section-15.5.3
[RFC 9425]: https://www.rfc-editor.org/rfc/rfc9425
[killbill]: https://github.com/killbill/killbill-api/blob/master/src/main/java/org/killbill/billing/entitlement/api/BlockingState.java
