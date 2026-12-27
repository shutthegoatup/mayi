# @shutthegoatup/mayi

Asks a [mayi](https://github.com/shutthegoatup/mayi) server whether the signed-in person
may do something, and reads its answers: may I, and if not, why. It has no dependencies.

## Asking

```ts
import { createClient } from "@shutthegoatup/mayi";
import { catalogue } from "./mayi.gen.ts"; // { "members.invite": "studio", … } as const

export const mayi = createClient({
  catalogue,
  url: "/access/v1/evaluations",
  subject: () => (me ? { type: "user", id: me.id } : undefined),
});

const d = await mayi.check("members.invite", { type: "studio", id: studioId });
if (!d.allowed) return forbidden(d);
```

- **One request.** Checks made in the same turn of the event loop go to the server
  together, however many there are and wherever on the page they are made. The same check
  asked twice is sent once. More than `maxEvaluations` checks (100, the server's default
  limit) go as several requests, and one that fails takes only its own answers with it.
- **Names the compiler knows.** The catalogue is each action the server declares and the
  type of resource it is done to; generate it from the server's own so the two stay the
  same. An action is a name in it and its resource is of that type, or the call does not
  compile.
- **No answer is not a no.** The promise rejects with `NoAnswer` when the server cannot
  say, cannot be reached, answers anything but 200, or nobody is signed in. A decision
  that resolves is a yes or a no, so `if (!d.allowed)` is a safe guard.
- **The person is the session's.** `subject` names the signed-in person exactly as the
  server's session does; the server refuses a request about anyone else. It is called
  for each check, so it follows a sign-in or sign-out, and checks for two people are two
  requests. On a server that answers for many people, it must give the person of the
  request in hand, such as from `AsyncLocalStorage`, which `fetch` then runs under too.
- **The app's own `fetch`.** Pass `fetch` to send the request the way the app's API calls
  are sent, with its credentials and its timeout. The client sets neither.

## An app's own reasons

mayi has five reasons: `permission`, `scope`, `standing`, `entitlement` and `quota`. An app
whose server refuses for others says what they are, and gives each one's problem `type`:

```ts
import { createClient, type StandardRefusal } from "@shutthegoatup/mayi";

type Refusal = StandardRefusal | { reason: "region"; region: { allowed: string } };

export const mayi = createClient<typeof catalogue, Refusal>({
  catalogue,
  url: "/access/v1/evaluations",
  subject,
  reasons: { region: "https://app.example/problems/region" },
});
```

`d.reason` is then one of `Refusal`'s, and one left out of `reasons` does not compile. A
reason the client was not told of is a plain refusal. mayi checks the facts of its own
reasons as they arrive, and takes the app's as they were sent.

Where the app's API has a schema, generate `Refusal` from it. From OpenAPI, that is a
`oneOf` of an object for each reason, with `reason` as its `discriminator`, which
`openapi-typescript` writes as the union above: `components["schemas"]["Refusal"]`.

## A refusal from the API

The server decides again when the request is made, and refuses with a problem that
carries the same reason and facts:

```ts
import { refusalIn } from "@shutthegoatup/mayi";

const refusal = await refusalIn(response); // undefined unless it is a mayi problem
if (refusal?.reason === "quota") showLimit(refusal.quota);
```

An app with reasons of its own passes the same list: `refusalIn<Refusal>(response, reasons)`.

A refusal the page did not expect means the answers it holds are out of date.

## Reading

```ts
import { readDecision, readProblem } from "@shutthegoatup/mayi";

const d = readDecision(await response.json());
if (!d) return null;                 // no answer: neither yes nor no
if (d.allowed) return <DomainForm />;
switch (d.reason) {
  case "entitlement": return <UpsellCard feature={d.entitlement.feature} />;
  case "quota":       return <LimitReached {...d.quota} />;
  case "standing":    return <BillingNotice stage={d.standing.stage} />;
  default:            return null;   // permission, or a reason this build does not know
}
```

With an answer that may be missing, guard on `if (!d?.allowed)`. A guard written
`if (d && !d.allowed)` lets no answer through.

- `readDecision(value)` reads one AuthZEN decision.
- `readEvaluations(response, checks)` reads the answer to several checks, in the order
  they were asked.
- `readProblem(body)` reads the body of a refused API call, and gives `undefined` for a
  problem that is not mayi's.

Each takes the app's own reasons as its last argument.

They follow section 6 of [the specification](../../../spec/README.md) and are tested
against its cases. What a reader shows is advice; the server decides again.

Status: before 1.0, a minor version may break what the last one did.

## Working on it

From `js/`: `npm ci`, then `npm run typecheck`, `npm test` and `npm run build`. The tests
run the TypeScript source directly, so they need Node.js 24.12 or newer. They read
`spec/cases` and reach nothing else.
