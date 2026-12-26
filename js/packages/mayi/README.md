# @shutthegoatup/mayi

Reads [mayi](https://github.com/shutthegoatup/mayi) answers in TypeScript: may I, and if
not, why. It has no dependencies.

```ts
import { readDecision, readProblem } from "@shutthegoatup/mayi";

const d = readDecision(await response.json());
if (!d) return null;                 // no answer: neither yes nor no
if (d.allowed) return <DomainForm />;
switch (d.reason) {
  case "entitlement": return <UpsellCard feature={d.entitlement.feature} />;
  case "quota":       return <LimitReached {...d.quota} />;
  case "standing":    return <BillingNotice stage={d.standing.stage} />;
  default:            return null;   // rbac, or a reason this build does not know
}
```

- `readDecision(value)` reads one AuthZEN decision.
- `readEvaluations(response, checks)` reads the answer to several checks, in the order
  they were asked.
- `readProblem(body)` reads the body of a refused API call, and gives `undefined` for a
  problem that is not mayi's.

Each follows section 6 of [the specification](../../../spec/README.md) and is tested
against its cases. What a reader shows is advice; the server decides again.

Status: draft, not published.

## Working on it

From `js/`: `npm ci`, then `npm run typecheck`, `npm test` and `npm run build`. The tests
run the TypeScript source directly, so they need Node.js 24.12 or newer. They read
`spec/cases` and reach nothing else.
