# mayi 0.1

Status: draft. Version `0.1`.

mayi decides whether a person, acting for a tenant, may do something, and when the answer
is no, says why in facts a client can act on: the feature is off, the tenant's billing
blocks it, the plan does not include it, a limit is reached, it is not set up yet, or this
person's role does not allow it.

This document is normative. The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL
NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY", and "OPTIONAL" are to be interpreted as
described in [BCP 14](https://www.rfc-editor.org/info/bcp14) ([RFC 2119], [RFC 8174]) when,
and only when, they appear in all capitals.

The JSON Schemas in [`schema/`](schema) and the conformance cases in [`cases/`](cases) are
part of this specification. Where prose and a case disagree, that is a bug in the
specification; report it.

[RFC 2119]: https://www.rfc-editor.org/rfc/rfc2119
[RFC 8174]: https://www.rfc-editor.org/rfc/rfc8174

## 1. Principles

1. **The engine decides; the app sells.** A decision carries facts only. It MUST NOT carry
   an upgrade URL, a plan to move to, a price, or message copy. The app turns the facts
   into an upgrade page, a setup page or a sentence, in its own words and language.
2. **Every failing reason, not the first.** A refusal reports the primary reason and every
   other reason that also fails, so a page can say "upgrade, then ask an owner to give you
   access" in one go.
3. **Who can fix it is a fact.** Whether this person can resolve a reason (an owner can
   pay, a member cannot) comes from the app. mayi knows no roles.
4. **Permissions stay in the app.** mayi defines no roles, policies or resource graphs.
   The app's authorizer (Cedar, OPA, a relationship query, its own code) answers whether
   the person holds a permission, and that answer is an input.
5. **Flags and standing are inputs.** A feature flag arrives as an
   [OpenFeature](https://openfeature.dev/specification/types) evaluation result. Billing
   standing arrives as blocks from a policy over time, never from a payment provider's
   status.
6. **Library-first, transport-agnostic.** mayi is a pure function from facts to a
   decision, and works fully in the app's own process. The same decision JSON serves
   in-process, over the app's own API, or from a separate decision service (section 7).
   Its inputs may be in-process (Cedar, OPA) or remote (SpiceDB, OpenFGA) behind the same
   interface.
7. **Storage-agnostic.** mayi keeps nothing and calls nothing: facts are values the app
   reads from wherever it stores them. Reference adapters may target Postgres.
8. **Readers fail closed.** A client that meets something it does not understand treats it
   as refused (section 8), so the vocabulary can grow without breaking old clients.

## 2. Terms

- **Tenant**: the account that pays, such as an organisation or workspace.
- **Person**: who is asking, acting for a tenant.
- **Check**: one thing a page or request needs to know, named by the app, such as
  `gift_cards.create`. A check states what it requires (section 3).
- **Facts**: what is known about the tenant and person now (section 4).
- **Decision**: the answer to a check given the facts (section 5).
- **Reason**: one way a check fails, with the facts about it (section 6).

## 3. Check

A check states what is required. Every member is OPTIONAL; a check that requires nothing
is allowed. Schema: [`check.schema.json`](schema/check.schema.json).

| Member | Type | Requires |
| --- | --- | --- |
| `flag` | string | the feature flag with this key is on |
| `access` | `read`, `write` or `change` | billing standing allows this access (section 6.2). Absent means `write`. |
| `feature` | string | the tenant's plan includes this feature |
| `limit` | string | the named limit has room for `requested` more |
| `requested` | integer ≥ 1 | how much of `limit` the action uses. Absent means 1. |
| `setup` | string | the tenant has configured this |
| `permission` | string | the person holds this permission |

A producer MUST reject a check with a member it does not know: ignoring a requirement
would allow what it should refuse.

`access` follows billing's access kinds: `read` leaves data as it was, `write` changes the
tenant's data, and `change` takes out or changes a plan, subscription or add-on. Paying,
updating a card and cancelling are never an access: no standing refuses them, since they
are how a tenant gets out of one. An action that writes data and changes the plan is two
checks.

## 4. Facts

Schema: [`facts.schema.json`](schema/facts.schema.json). Every member is OPTIONAL. A fact
that a check needs and that is absent fails closed, as each subsection says.

### 4.1 `flags`

An object from flag key to an evaluation result, in the shape of the [OpenFeature Remote
Evaluation Protocol](https://github.com/open-feature/protocol/blob/main/service/openapi.yaml)
(OFREP) and the OpenFeature evaluation details: `key`, `value`,
`variant`, `reason`, `errorCode`, `errorDetails`, `metadata`. Only `value` is read. The
flag is on if and only if `value` is the JSON boolean `true`.

OpenFeature returns the caller's default value when evaluation fails
([Requirement 1.4.10](https://openfeature.dev/specification/sections/flag-evaluation)), so
a result with an `errorCode` and a `value` of `true` is on: the app chose to fail open for
that flag. A result with no `value`, a non-boolean `value`, or no result at all for the
key, is off.

### 4.2 `standing`

What the tenant's billing blocks now: `stage`, a name a client may show (the shared names
are `active`, `grace`, `read_only` and `locked`), and `blocks`, a set of block names. The
producer works out the standing from its policy, at now, with any waivers applied, before
it is a fact. See section 6.2 for what each block refuses.

### 4.3 `entitlements`

An array of the feature keys the tenant's plan includes. The name and shape follow the
WorkOS access token's `entitlements` claim. Absent means none.

### 4.4 `limits`

An object from limit name to usage: `limit` (integer ≥ 0), `used` (integer ≥ 0),
`unlimited` (boolean), and `resets_at` (RFC 3339 date-time), when it resets. A limit with
`unlimited: true` always has room. A limit name with no entry has a limit of 0 and nothing
used: an app that forgot to say how much a tenant may use refuses rather than allows.

Integers in facts and decisions MUST be within ±(2^53 − 1), so that a reader without
64-bit integers reads them exactly.

### 4.5 `configured`

An array of the setup keys the tenant has configured. Absent means none.

### 4.6 `permissions`

An array of the permissions the person holds for this tenant and resource, as the app's
authorizer answered. The name and shape follow the WorkOS access token's `permissions`
claim. An implementation MAY take the permission answer from a function instead of a
list (section 9). Any answer that is not a definite yes is a no: an authorizer error, a
Cedar `Deny`, or a relationship check that is only conditional on context the app did not
supply.

### 4.7 `resolves`

An array of reason codes this person can resolve themselves, such as
`["standing", "feature", "limit", "setup"]` for an owner and `[]` for a member. The app
derives it from its own roles. `disabled` is never resolvable, even if listed.

## 5. Decision

A decision is an AuthZEN Authorization API 1.0 Decision
([§5.5](https://openid.net/specs/authorization-api-1_0.html)): a REQUIRED boolean
`decision`, and an OPTIONAL `context` object. mayi defines the members of `context`.
Schema: [`decision.schema.json`](schema/decision.schema.json).

```json
{
  "decision": false,
  "context": {
    "reason": "limit",
    "reasons": [
      {"reason": "limit", "feature": "seats", "limit": 5, "used": 5, "requested": 1, "resolvable": false},
      {"reason": "role", "permission": "members:invite", "resolvable": false}
    ],
    "resolvable": false
  }
}
```

An allowed decision is `{"decision": true}`. It MUST NOT carry reasons.

A refused decision MUST have a `context` with:

- `reasons`: every failing reason, in the order of section 6.1. The first is the primary
  reason.
- `reason`: the primary reason's code, so a client can switch on one string.
- `resolvable`: `true` if and only if this person can resolve every reason in `reasons`,
  and so could make the check pass without anyone else.

Each reason object has `reason`, its code, `resolvable`, whether this person can resolve
it, and the facts for its code (section 6). A producer MUST NOT add members that are not
facts, such as copy or URLs. A reader MUST ignore members it does not know.

## 6. Reasons

### 6.1 Order and evaluation

A producer evaluates every requirement of the check and reports every one that fails, in
this order: tenant-level reasons first, then person-level.

| Order | Code | Level | Fails when | Facts in the reason |
| --- | --- | --- | --- | --- |
| 1 | `disabled` | tenant | the flag is off | none |
| 2 | `standing` | tenant | a block refuses `access` | `stage`, `blocks`, `access` |
| 3 | `feature` | tenant | `feature` is not in `entitlements` | `feature` |
| 4 | `limit` | tenant | `used + requested > limit` | `feature`, `limit`, `used`, `requested`, `resets_at` |
| 5 | `setup` | tenant | `setup` is not in `configured` | `setup` |
| 6 | `role` | person | the person does not hold `permission` | `permission` |

**`disabled` hides everything.** When the flag is off, the decision MUST contain the
`disabled` reason alone, whatever else fails: a feature that is off for a tenant does not
exist for it, so there is nothing to upsell, set up or ask for. A client MUST present a
`disabled` decision as absent (hidden, or not found), never as an upsell.

The order is mayi's own. It puts what the tenant must fix before what the person must ask
for, because asking an owner for a role is pointless while the plan forbids it anyway.

### 6.2 `standing`

The block names follow Kill Bill's blocking states (`isBlockEntitlement`, `isBlockChange`,
`isBlockBilling` in [`BlockingState`](https://github.com/killbill/killbill-api/blob/master/src/main/java/org/killbill/billing/entitlement/api/BlockingState.java)),
plus `writes`, which is mayi's (from github.com/shutthegoatup/billing's `BlockWrites`):

| Block | Kill Bill | Refuses |
| --- | --- | --- |
| `writes` | — | `write` |
| `entitlement` | `isBlockEntitlement` | `read`, `write` |
| `change` | `isBlockChange` | `change` |
| `billing` | `isBlockBilling` | nothing: no charges accrue; the app pauses collection |

The block names are a closed set in this version: facts with another name are invalid,
and a producer MUST refuse to decide on them. A new block comes with a new minor version.
An implementation whose access type can hold a value other than `read`, `write` and
`change` MUST refuse it by `writes`, `entitlement` and `change`, as billing does.

The blocks are orthogonal, as Kill Bill's are: `entitlement` alone leaves `change`
allowed, so the tenant of an ended subscription can take out another. A lock that should
also refuse a change sets `change` too.

The `standing` reason's `blocks` are those that refused this access, in the order of the
table; `stage` and `access` are from the facts and the check.

### 6.3 `limit`

`requested` defaults to 1. A check passes when `used + requested ≤ limit`, so a tenant
with 5 of 5 seats cannot add a sixth, and a tenant over its limit after a downgrade
cannot add more but is not otherwise refused. The reason's `feature` is the limit's name
(billing's denial names it the same way), and `resets_at` is present only if the fact
has it.

### 6.4 `setup`

The plan includes it but the tenant has not configured it, such as payments not yet
connected. No surveyed product has this reason; it is mayi's. A client shows a setup page,
not an upgrade.

### 6.5 Unknown codes

The set of codes will grow. A producer MUST NOT emit a code this version does not define
unless the reader can be expected to know it. A reader MUST treat a reason code it does
not know as a refusal with no further facts (section 8).

## 7. Transports

### 7.1 Decisions document

The app sends a client one document per tenant and person, so a page picks its state
(show, hide, upsell, set up, ask an owner) before the person acts. Schema:
[`document.schema.json`](schema/document.schema.json).

```json
{
  "mayi": "0.1",
  "subject": {"type": "user", "id": "u_1"},
  "resource": {"type": "tenant", "id": "t_1"},
  "evaluated_at": "2026-12-25T10:00:00Z",
  "expires_at": "2026-12-25T11:00:00Z",
  "decisions": {
    "gift_cards.create": {"decision": true},
    "reports.export": {"decision": false, "context": {"reason": "feature", "reasons": [{"reason": "feature", "feature": "reports", "resolvable": true}], "resolvable": true}}
  }
}
```

- `mayi` is the specification version, REQUIRED.
- `subject` and `resource` are AuthZEN entities (`type`, `id`), REQUIRED.
- `evaluated_at` is when the facts were read, REQUIRED. `expires_at`, OPTIONAL, is the
  earliest time a decision could change without anyone acting, such as a standing's next
  stage or a limit's reset. A client SHOULD fetch the document again by then, and after
  any refusal from the server.
- `decisions` maps check names to decisions. A check missing from the document is refused
  (section 8).

The document is advisory. The server MUST decide again on every request it serves.

A document, not token claims, because:
- limits change with every use;
- standing moves on a schedule;
- a flag can be turned off mid-session.

WorkOS puts `entitlements`, `feature_flags` and `permissions` in the access token, and its
docs say a change shows "the next time the user logs in or the session is refreshed"
([Stripe entitlements](https://workos.com/docs/authkit/add-ons/stripe), [access
token](https://workos.com/docs/authkit/sessions/integrating-sessions/access-token)), and
refuse a signed token over 3,072 bytes. A list of keys fits a token; usage, standing and
every failing reason do not. An app MAY still put the plain keys in its token for routing.

### 7.2 Refusal

A request refused by a decision is answered with an RFC 9457 problem
([RFC 9457](https://www.rfc-editor.org/rfc/rfc9457)) whose extension members are the
decision's `context`: `reason`, `reasons`, `resolvable`. Its `type` is
`https://shutthegoatup.com/mayi/problems/<code>`, and its `status` and `title` follow the
primary reason. Schema: [`problem.schema.json`](schema/problem.schema.json).

| Primary reason | Status | `title` |
| --- | --- | --- |
| `disabled` | 404 | `Not Found`, with `type` `about:blank` and no extension members |
| `standing` | 402 | `Billing standing does not allow this` |
| `feature` | 402 | `Not included in the plan` |
| `limit` | 402 | `Limit reached` |
| `setup` | 409 | `Setup required` |
| `role` | 403 | `Not permitted` |
| other | 403 | — |

- `disabled` is 404 because RFC 9110 lets a server hide a forbidden resource's existence
  that way ([§15.5.4](https://www.rfc-editor.org/rfc/rfc9110#section-15.5.4)). The body
  is the same as for anything that does not exist, so it reveals nothing.
- 402 is "reserved for future use" ([RFC 9110
  §15.5.3](https://www.rfc-editor.org/rfc/rfc9110#section-15.5.3)). mayi uses it, as
  billing already does, for what paying would allow, so a client tells it apart from
  403 without reading the body.
- `setup` is 409: "a conflict with the current state of the target resource … used in
  situations where the user might be able to resolve the conflict and resubmit the
  request" ([§15.5.10](https://www.rfc-editor.org/rfc/rfc9110#section-15.5.10)). It is
  not 403, which would read as a missing role, nor 402, since paying does not fix it.
- `role` is 403 ([§15.5.4](https://www.rfc-editor.org/rfc/rfc9110#section-15.5.4)).

The status follows the primary reason even when a person-level reason also fails. A 402
with `resolvable: false` tells a member to ask an owner to upgrade.

The producer MUST NOT set `detail` from mayi. The app MAY set `detail` and `instance` in
its own words. `title` is a fixed label for the type, as RFC 9457 §3.1.3 asks; an app MAY
localise it.

The type URIs are identifiers, not links: RFC 9457 allows a non-resolvable type URI and
says consumers "SHOULD NOT automatically dereference" it (§3.1.1).

An AuthZEN decision point answers a deny with 200 and `{"decision": false}`
(§10.1.2). That is a different layer: mayi's problem is the app refusing the person's
request, not a decision point answering the app.

## 8. Reading

A reader is a client that interprets a decision, a decisions document or a problem. It
MUST behave as the `read` cases say. In short:

- Allowed if and only if `decision` is the JSON boolean `true`. Anything else, including a
  missing or malformed decision, is refused.
- The primary reason is `context.reason` if it is a code this version defines, and
  `unknown` otherwise. An `unknown` refusal is shown as a generic "you can't do this",
  never as an upsell, and never hidden.
- `disabled` is hidden.
- Resolvable if and only if `context.resolvable` is `true`.
- A check missing from a document is refused, with primary reason `unknown`.
- A problem is read as its extension members. A 404 problem without them reads as
  `disabled`: hidden, exactly as a client treats anything that does not exist.
- Members a reader does not know are ignored (RFC 9457 §3.2 asks the same of problem
  extensions).

## 9. Inputs from other systems

An implementation SHOULD take each input through a small interface, so an app plugs in
its own systems without mayi depending on them.

- **Flags**: an OpenFeature client's boolean evaluation details. `value` is copied.
  `reason` (`STATIC`, `DEFAULT`, `TARGETING_MATCH`, `SPLIT`, `CACHED`, `DISABLED`,
  `UNKNOWN`, `STALE`, `ERROR`) and `errorCode` are not read: they explain the flag, not
  the decision.
- **Standing**: github.com/shutthegoatup/billing's `entitlement.Standing`. `BlockWrites`,
  `BlockEntitlement`, `BlockChange` and `BlockBilling` are `writes`, `entitlement`,
  `change` and `billing`; its `Read`, `Write` and `Change` are `read`, `write` and
  `change`.
- **Permissions**: any authorizer, behind one function from a permission to a yes or no.
  A Cedar `Allow`, an OPA rule that is `true`, or a relationship check with permission
  is yes. Anything else is no (section 4.6).

[Prior art](prior-art.md) compares the systems these inputs come from.

## 10. Conformance

[`cases/`](cases) holds language-neutral cases, each file validated by
[`cases.schema.json`](schema/cases.schema.json).

- A `decide` case gives a `check` and `facts`, and the `decision` and problem `status` a
  producer MUST return. Producers MUST pass every `decide` case. A decision is compared as
  JSON: member order does not matter, array order does.
- A `read` case gives a `decision`, `document` and `check`, or `problem`, and what a
  reader MUST conclude. Readers MUST pass every `read` case, and MUST read every `decide`
  case's `decision` as allowed or refused, with its primary reason.

A change to this specification lands with the cases that show it.

## 11. Versioning

The version is `MAJOR.MINOR`. A minor version may add reason codes, members and cases;
readers already treat what they do not know as refused or ignored. A major version may
change what a defined member means. Each schema's `$id` carries the version.
