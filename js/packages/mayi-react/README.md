# @shutthegoatup/mayi-react

Shows part of a page if the signed-in person may do something and, when they may not,
shows why. `<MayI>`, `useMayI` and a provider, over
[`@shutthegoatup/mayi`](../mayi) and the app's own
[TanStack Query](https://tanstack.com/query) client. It needs React 19.

## Setting up

```tsx
// mayi.ts
import { createClient } from "@shutthegoatup/mayi";
import { createMayI } from "@shutthegoatup/mayi-react";
import { catalogue } from "./mayi.gen.ts";

const client = createClient({ catalogue, url: "/access/v1/evaluations", subject });

// "studio" is the type of resource a check is about when it names none.
export const { MayIProvider, MayI, useMayI, queries } = createMayI(client, "studio");
```

```tsx
<QueryClientProvider client={queryClient}>
  <MayIProvider
    resource={{ type: "studio", id: studioId }}
    refused={{
      entitlement: UpsellCard, // the app's own copy, plans and prices
      quota: LimitReached,
      standing: BillingNotice,
      rbac: null, // nothing
    }}
  >
    <App />
  </MayIProvider>
</QueryClientProvider>
```

`refused` says what a refusal shows, by its reason: a component given the refusal as
`decision`, or `null` for nothing. It names all four reasons, so a reason nobody decided
how to show does not compile. Declare the components outside render, as any component is.

## Asking

```tsx
<MayI do="members.invite">
  <InviteButton />
</MayI>

<MayI do="project.update" on={{ type: "project", id }}>
  <EditButton />
</MayI>

// one place shows something of its own for a reason
<MayI do="members.invite" quota={(d) => <SeatsFull used={d.quota.used} of={d.quota.hardLimit} />}>
  <InviteButton />
</MayI>
```

- **Yes shows the children. A refusal never does.** It shows what the check gives for
  its reason (something to render, a function of the refusal, or `null`), else what the
  provider gives.
- **A refusal with no reason shows nothing.** One whose reason this build does not know,
  or whose facts cannot be read, is a plain no. It is never shown as one of the four.
- **Names the compiler knows.** `do` is an action in the catalogue and `on` a resource of
  that action's type, or the page does not compile. `on` may be left out only for an
  action done to the provider's type of resource. One given as `undefined`, such as while
  it loads, has no answer: the check does not fall back to the provider's.
- **One request.** The checks in a render go to the server together, however many there
  are, and the same check in two places is asked once.

By hand, with the same answers:

```tsx
const d = useMayI("custom_domain.set");
if (!d) return null; // no answer
if (d.allowed) return <DomainForm />;
switch (d.reason) {
  case "entitlement":
    return <UpsellCard feature={d.entitlement.feature} />;
  case "quota":
    return <LimitReached {...d.quota} />;
  case "standing":
    return <BillingNotice stage={d.standing.stage} />;
  default:
    return null; // rbac, or a reason this build does not know
}
```

Who can fix it is another check:

```tsx
function UpsellCard({ decision }: { decision: RefusedFor<"entitlement"> }) {
  return (
    <Card>
      <p>{t(`upsell.${decision.entitlement.feature}`)}</p>
      <MayI do="plan.change" rbac={<p>{t("upsell.askAnOwner")}</p>}>
        <UpgradeButton />
      </MayI>
    </Card>
  );
}
```

## No answer

There is no answer while a check is being asked, when the server cannot say or cannot be
reached, and while nobody is signed in. That is neither yes nor no. `useMayI` gives
`undefined`, and `<MayI>` hides its children, or shows them under a provider with
`noAnswer="show"`. An app decides that once and writes it down
([the specification](../../../spec/README.md), section 6.5).

- A check with no answer is asked again up to three times, as TanStack Query retries by
  default. Nothing is asked while nobody is signed in, and a check asked for someone who
  has since signed out is not asked again as them.
- An answer the page already has stays until a newer one comes. Asking again and getting
  no answer does not take it away.
- A check the page wrote wrongly is not "no answer": a resource with no id, a `<MayI>`
  with no provider above it. It is thrown at once, to the nearest error boundary.

## Keeping answers current

Answers are TanStack Query data under the key `queries.all`.

```ts
import { refusalIn } from "@shutthegoatup/mayi";

// The API refused something this page offered: the answers it holds are out of date.
if (await refusalIn(response)) void queryClient.invalidateQueries({ queryKey: queries.all });
```

Do the same after a change that alters what people may do, such as a seat taken or a
plan changed. Every check on the page is then asked again, in one request.

How long an answer stays fresh and when it is asked again unprompted are the app's
`QueryClient`'s to say. Set them for these answers alone with
`queryClient.setQueryDefaults(queries.all, { staleTime: 30_000 })`. This package sets
only how a check with no answer is retried and that a mistake is thrown.

### When the person changes

The signed-in person is part of each key, and an answer is kept only for the person it
was asked for. The server is not: give each `createMayI` a `QueryClient` of its own if an
app asks two.

A check reads who is signed in when it renders, and it renders whenever its provider
does. So put the provider where it renders again when the person changes: every check
below it then asks for the new person, and shows none of the last one's answers
meanwhile.

Where the provider would not render again, call
`queryClient.resetQueries({ queryKey: queries.all })` when the person changes. It drops
the last person's answers, and every check that showed one asks for whoever is signed in
now, or hides if nobody is. Without it such a check keeps showing the last person's
answer. `removeQueries` drops the answers too, but does not change what a check shows.

A check that was rendered while nobody was signed in has no answer to drop: it asks only
when it renders again.

## Outside React

`queries.check` is a check as TanStack Query options, so that a route loader asks through
the same cache and the page's first render already holds the answer:

```ts
const d = await queryClient.query({
  ...queries.check("plan.change", { type: "studio", id: studioId }),
  staleTime: "static",
});
if (!d.allowed) throw new HttpError(403, "Forbidden");
```

It rejects with `NoAnswer` after asking once. On a TanStack Query without `query`,
`ensureQueryData` takes the same options.

Status: before 1.0, a minor version may break what the last one did.

## Working on it

From `js/`: `npm ci`, then `npm run typecheck`, `npm test` and `npm run build`. Each builds
`@shutthegoatup/mayi` first, which this package reads as an app would. The tests run on
[Vitest](https://vitest.dev) with [React Testing Library](https://testing-library.com)
in happy-dom, and reach nothing else. `test/*.types.tsx` is only compiled: it holds what
must not compile.
