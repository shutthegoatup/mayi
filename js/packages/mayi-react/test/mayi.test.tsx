import { createClient, type Fetch, NoAnswer, refusalIn, type Subject } from "@shutthegoatup/mayi";
import { keepPreviousData, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { Component, memo, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { catalogue } from "../../mayi/test/catalogue.gen.ts";
import { createMayI, type RefusedFor, type RefusedWith } from "../src/index.ts";

interface Check {
  action: { name: string };
  resource: { type: string; id: string };
}

interface Sent {
  subject: unknown;
  evaluations: Check[];
}

const u42 = { type: "user", id: "u_42" };
const u7 = { type: "user", id: "u_7" };
const studio = { type: "studio", id: "st_9" } as const;
const project = (id: string) => ({ type: "project", id }) as const;

const yes = { decision: true };
const notTheirs = { decision: false, context: { reason: "rbac" } };
const readOnly = { decision: false, context: { reason: "standing", standing: { stage: "read_only" } } };
const notInPlan = {
  decision: false,
  context: { reason: "entitlement", entitlement: { feature: "custom_domain" } },
};
const seatsFull = {
  decision: false,
  context: { reason: "quota", quota: { name: "seats", used: 5, hardLimit: 5 } },
};
const cannotSay = { decision: false, context: { error: { message: "no answer" } } };

const oneOfEach: Record<string, unknown> = {
  "plan.change": notTheirs,
  "export.create": readOnly,
  "custom_domain.set": notInPlan,
  "members.invite": seatsFull,
};
const byAction = (check: Check) => oneOfEach[check.action.name] ?? yes;

const Ask = () => <p>ask an owner</p>;
const Pay = ({ decision }: { decision: RefusedFor<"standing"> }) => <p>pay: {decision.standing.stage}</p>;
const Upsell = ({ decision }: { decision: RefusedFor<"entitlement"> }) => (
  <p>buy {decision.entitlement.feature}</p>
);
const SeatsFull = ({ decision: { quota } }: { decision: RefusedFor<"quota"> }) => (
  <p>
    {quota.used} of {quota.hardLimit} {quota.name}
  </p>
);

const nothing: RefusedWith = { rbac: null, standing: null, entitlement: null, quota: null };
const everything: RefusedWith = { rbac: Ask, standing: Pay, entitlement: Upsell, quota: SeatsFull };

class Boundary extends Component<{ children: ReactNode }, { caught: unknown }> {
  state: { caught: unknown } = { caught: undefined };

  static getDerivedStateFromError(caught: unknown): { caught: unknown } {
    return { caught };
  }

  render(): ReactNode {
    const { caught } = this.state;
    if (!(caught instanceof Error)) return this.props.children;
    return (
      <p>
        caught {caught.name}: {caught.message}
      </p>
    );
  }
}

// A page, and a decision point that answers each of its checks with what `answer` gives
// and keeps what it was sent.
function page({
  answer = () => yes,
  who = () => u42,
}: {
  answer?: (check: Check) => unknown;
  who?: () => Subject | undefined;
} = {}) {
  const sent: Sent[] = [];
  const fetch: Fetch = async (_url, init) => {
    const body: Sent = JSON.parse(init.body);
    sent.push(body);
    return { status: 200, json: async () => ({ evaluations: body.evaluations.map(answer) }) };
  };
  const client = createClient({ catalogue, url: "/access/v1/evaluations", subject: who, fetch });
  // Running every timer would otherwise collect an answer that nothing on the page reads.
  const queryClient = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } });

  function show(ui: ReactNode) {
    return render(ui, {
      onCaughtError: () => {},
      wrapper: ({ children }) => (
        <QueryClientProvider client={queryClient}>
          <Boundary>{children}</Boundary>
        </QueryClientProvider>
      ),
    });
  }

  return { ...createMayI(client, "studio"), sent, queryClient, show };
}

// Runs the page on until every check has its answer, or has gone without one.
const answered = () =>
  act(async () => {
    await vi.runAllTimersAsync();
  });

// Runs the page on for less time than a retry waits.
const soon = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(50);
  });

const shown = () => [...document.querySelectorAll("p")].map((p) => p.textContent);

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("one request", () => {
  test("twenty-five <MayI> in one render are one request, each showing its own answer", async () => {
    const { MayIProvider, MayI, sent, show } = page({
      answer: (check) => (Number(check.resource.id) % 2 ? notTheirs : yes),
    });
    const ids = Array.from({ length: 25 }, (_, i) => String(i + 1));
    show(
      <MayIProvider resource={studio} refused={nothing}>
        {ids.map((id) => (
          <MayI key={id} do="project.update" on={project(id)}>
            <p>{id}</p>
          </MayI>
        ))}
        <MayI do="project.update" on={project("2")}>
          <p>2 again</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(sent).toHaveLength(1);
    expect(sent[0]?.subject).toEqual(u42);
    expect(sent[0]?.evaluations).toHaveLength(25);
    expect(shown()).toEqual([...ids.filter((id) => Number(id) % 2 === 0), "2 again"]);
  });
});

describe("what a refusal shows", () => {
  test("what the provider gives for its reason, with its facts, and never the children", async () => {
    const { MayIProvider, MayI, show } = page({ answer: byAction });
    show(
      <MayIProvider resource={studio} refused={everything}>
        <MayI do="plan.change">
          <p>change plan</p>
        </MayI>
        <MayI do="export.create">
          <p>export</p>
        </MayI>
        <MayI do="custom_domain.set">
          <p>set domain</p>
        </MayI>
        <MayI do="members.invite">
          <p>invite</p>
        </MayI>
        <MayI do="support.call">
          <p>call</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(shown()).toEqual(["ask an owner", "pay: read_only", "buy custom_domain", "5 of 5 seats", "call"]);
  });

  test("nothing, for a reason the provider gives nothing for", async () => {
    const { MayIProvider, MayI, show } = page({ answer: byAction });
    show(
      <MayIProvider resource={studio} refused={{ ...everything, quota: null }}>
        <MayI do="members.invite">
          <p>invite</p>
        </MayI>
        <MayI do="custom_domain.set">
          <p>set domain</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(shown()).toEqual(["buy custom_domain"]);
  });

  test("what the check itself gives for that reason, in place of the provider's", async () => {
    const { MayIProvider, MayI, show } = page({ answer: byAction });
    show(
      <MayIProvider resource={studio} refused={everything}>
        <MayI do="members.invite" quota={(d) => <p>{d.quota.hardLimit} is the most</p>}>
          <p>invite</p>
        </MayI>
        <MayI do="plan.change" rbac={<p>owners change the plan</p>}>
          <p>change plan</p>
        </MayI>
        <MayI do="custom_domain.set" entitlement={null}>
          <p>set domain</p>
        </MayI>
        <MayI do="export.create" quota={<p>another reason's</p>}>
          <p>export</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(shown()).toEqual(["5 is the most", "owners change the plan", "pay: read_only"]);
  });

  test.each([
    ["no reason", { decision: false }],
    ["a reason this build does not know", { decision: false, context: { reason: "region" } }],
    ["a reason without its facts", { decision: false, context: { reason: "quota" } }],
  ])("nothing, for a refusal with %s", async (_, plain) => {
    const { MayIProvider, MayI, sent, show } = page({ answer: () => plain });
    show(
      <MayIProvider resource={studio} refused={everything}>
        <MayI do="members.invite" rbac={<p>ask</p>} quota={<p>full</p>}>
          <p>invite</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(sent).toHaveLength(1);
    expect(shown()).toEqual([]);
  });
});

describe("no answer", () => {
  function both(
    { MayIProvider, MayI }: ReturnType<typeof page>,
    refused: RefusedWith = everything,
  ): ReactNode {
    return (
      <>
        <MayIProvider resource={studio} refused={refused}>
          <MayI do="members.invite">
            <p>where it hides</p>
          </MayI>
        </MayIProvider>
        <MayIProvider resource={studio} refused={refused} noAnswer="show">
          <MayI do="members.invite">
            <p>where it shows</p>
          </MayI>
        </MayIProvider>
      </>
    );
  }

  test("is hidden until the answer comes, or shown where the provider says so", async () => {
    const a = page();
    a.show(both(a));
    expect(shown()).toEqual(["where it shows"]);

    await answered();
    expect(shown()).toEqual(["where it hides", "where it shows"]);
  });

  test("from a server that cannot say is neither a yes nor a refusal, and is asked for three times more", async () => {
    const a = page({ answer: () => cannotSay });
    a.show(both(a));
    await answered();

    expect(a.sent).toHaveLength(4);
    expect(shown()).toEqual(["where it shows"]);
  });

  test("is all there is while nobody is signed in, and nothing is asked", async () => {
    const a = page({ who: () => undefined });
    a.show(both(a));
    await answered();

    expect(a.sent).toHaveLength(0);
    const { queryKey } = a.queries.check("members.invite", studio);
    expect(a.queryClient.getQueryState(queryKey)?.fetchFailureCount).toBe(0);
    expect(shown()).toEqual(["where it shows"]);
  });

  test("does not take away an answer the page already has", async () => {
    let down = false;
    const a = page({ answer: () => (down ? cannotSay : seatsFull) });
    a.show(both(a));
    await answered();
    expect(shown()).toEqual(["5 of 5 seats", "5 of 5 seats"]);

    down = true;
    void a.queryClient.invalidateQueries({ queryKey: a.queries.all });
    await answered();

    expect(a.sent).toHaveLength(5);
    expect(shown()).toEqual(["5 of 5 seats", "5 of 5 seats"]);
  });
});

describe("a check the page wrote wrongly", () => {
  test("is thrown at once, not asked and not asked again", async () => {
    const { MayIProvider, MayI, queries, queryClient, sent, show } = page();
    show(
      <MayIProvider resource={studio} refused={nothing} noAnswer="show">
        <MayI do="project.update" on={project("")}>
          <p>edit</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(shown()).toEqual(["caught TypeError: mayi: the project that project.update is done to has no id"]);
    expect(sent).toHaveLength(0);
    const { queryKey } = queries.check("project.update", project(""));
    expect(queryClient.getQueryState(queryKey)?.fetchFailureCount).toBe(1);
  });

  test("is thrown when it has no provider, or names no resource and has none to fall back on", () => {
    const { MayI, useMayI, show } = page();
    function Bare(): ReactNode {
      return useMayI("plan.change")?.allowed ? <p>change plan</p> : null;
    }
    show(<MayI do="plan.change" />);
    show(<Bare />);

    expect(shown()).toEqual([
      "caught Error: mayi: <MayI> needs a <MayIProvider> above it",
      "caught Error: mayi: plan.change names no resource and has no <MayIProvider> above it",
    ]);
  });

  test("is thrown when the provider's resource is not of the type checks fall back on", () => {
    const { MayIProvider, show } = page();
    // @ts-expect-error the provider's resource is a studio
    show(<MayIProvider resource={project("p_7")} refused={nothing} />);

    expect(shown()).toEqual(["caught TypeError: mayi: the provider's resource is a studio, not a project"]);
  });
});

describe("keeping answers current", () => {
  test("after the API refuses with a mayi problem, every check on the page is asked again in one request", async () => {
    let seats = 4;
    const { MayIProvider, MayI, queries, queryClient, sent, show } = page({
      answer: (check) => (check.action.name === "members.invite" && seats === 5 ? seatsFull : yes),
    });
    show(
      <MayIProvider resource={studio} refused={everything}>
        <MayI do="members.invite">
          <p>invite</p>
        </MayI>
        <MayI do="plan.change">
          <p>change plan</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();
    expect(shown()).toEqual(["invite", "change plan"]);

    seats = 5;
    const refusal = await refusalIn({
      headers: { get: () => "application/problem+json" },
      clone: () => ({
        json: async () => ({
          type: "https://shutthegoatup.com/mayi/problems/quota",
          title: "Limit reached",
          status: 403,
          quota: { name: "seats", used: 5, hardLimit: 5 },
        }),
      }),
    });
    if (refusal) void queryClient.invalidateQueries({ queryKey: queries.all });
    await answered();

    expect(refusal?.reason).toBe("quota");
    expect(shown()).toEqual(["5 of 5 seats", "change plan"]);
    expect(sent.map((request) => request.evaluations.length)).toEqual([2, 2]);
  });

});

describe("when the signed-in person changes", () => {
  // A page whose one check is memoized, as a compiler or `memo` leaves most of a page: it
  // renders again only for its own answer or its provider.
  function memoized({ MayIProvider, MayI }: ReturnType<typeof page>) {
    const Invite = memo(function Invite(): ReactNode {
      return (
        <MayI do="members.invite">
          <p>invite</p>
        </MayI>
      );
    });
    return function Page(): ReactNode {
      return (
        <MayIProvider resource={studio} refused={everything}>
          <Invite />
        </MayIProvider>
      );
    };
  }

  test("every check renders again with its provider, and asks for whoever is signed in by then", async () => {
    let who: Subject | undefined;
    const a = page({ answer: () => (who === u42 ? yes : notTheirs), who: () => who });
    const Page = memoized(a);
    const view = a.show(<Page />);
    await answered();
    expect(a.sent).toHaveLength(0);
    expect(shown()).toEqual([]);

    who = u42;
    view.rerender(<Page />);
    await answered();
    expect(shown()).toEqual(["invite"]);

    who = u7;
    view.rerender(<Page />);
    expect(shown()).toEqual([]);

    await answered();
    expect(shown()).toEqual(["ask an owner"]);
    expect(a.sent.map((request) => request.subject)).toEqual([u42, u7]);
  });

  test("a page that has not rendered since asks for the new person at once when its answers are asked for again", async () => {
    let who = u42;
    const a = page({ answer: () => (who === u42 ? yes : notTheirs), who: () => who });
    const Page = memo(memoized(a));
    a.show(<Page />);
    await answered();
    const last = a.queries.check("members.invite", studio).queryKey;

    who = u7;
    void a.queryClient.invalidateQueries({ queryKey: a.queries.all });
    await soon();

    expect(shown()).toEqual(["ask an owner"]);
    expect(a.sent.map((request) => request.subject)).toEqual([u42, u7]);
    expect(a.queryClient.getQueryData(last)).toEqual({ allowed: true });
  });

  test.each([
    { what: "asks for the next person", next: u7, shows: ["ask an owner"], asked: [u42, u7] },
    { what: "hides what it showed once nobody is signed in", next: undefined, shows: [], asked: [u42] },
  ])("resetting the answers drops the last person's, and a page that has not rendered since $what", async ({
    next,
    shows,
    asked,
  }) => {
    let who: Subject | undefined = u42;
    const a = page({ answer: () => (who === u42 ? yes : notTheirs), who: () => who });
    const Page = memo(memoized(a));
    a.show(<Page />);
    await answered();
    const last = a.queries.check("members.invite", studio).queryKey;

    who = next;
    void a.queryClient.resetQueries({ queryKey: a.queries.all });
    await soon();

    expect(shown()).toEqual(shows);
    expect(a.sent.map((request) => request.subject)).toEqual(asked);
    expect(a.queryClient.getQueryData(last)).toBeUndefined();
  });

  test("an answer that comes back after it is not shown, and the check asks for the new person at once", async () => {
    let who = u42;
    const a = page({
      answer: () => {
        const theirs = who === u42 ? yes : notTheirs;
        who = u7;
        return theirs;
      },
      who: () => who,
    });
    const Page = memo(memoized(a));
    a.show(<Page />);
    await soon();

    expect(shown()).toEqual(["ask an owner"]);
    expect(a.sent.map((request) => request.subject)).toEqual([u42, u7]);
  });

  test("a check whose person changes before it goes is no answer for either", async () => {
    let who = u42;
    const { queries, sent } = page({ answer: () => notTheirs, who: () => who });
    const lost = expect(queries.check("plan.change", studio).queryFn()).rejects.toBeInstanceOf(NoAnswer);

    who = u7;
    await vi.runAllTimersAsync();

    await lost;
    expect(sent.map((request) => request.subject)).toEqual([u42]);
  });

  test("an answer that comes back after it is kept for nobody, and is not asked for again as someone else", async () => {
    let who = u42;
    const { queries, queryClient, sent } = page({
      answer: () => {
        who = u7;
        return yes;
      },
      who: () => who,
    });
    const check = queries.check("plan.change", studio);
    const lost = expect(queryClient.query(check)).rejects.toBeInstanceOf(NoAnswer);
    await vi.runAllTimersAsync();

    await lost;
    expect(queryClient.getQueryData(check.queryKey)).toBeUndefined();
    await expect(queryClient.query(check)).rejects.toBeInstanceOf(NoAnswer);
    expect(sent).toHaveLength(1);
  });
});

describe("where the app has every query show the last one's data until its own comes", () => {
  test.each([
    { what: "person", next: u7, on: studio },
    { what: "resource", next: u42, on: { type: "studio", id: "st_10" } as const },
    { what: "sign-out", next: undefined, on: studio },
  ])("a check after a change of $what shows no other's answer", async ({ next, on }) => {
    let who: Subject | undefined = u42;
    const a = page({ who: () => who });
    a.queryClient.setDefaultOptions({ queries: { gcTime: Infinity, placeholderData: keepPreviousData } });
    const ui = (resource: { type: "studio"; id: string }) => (
      <a.MayIProvider resource={resource} refused={everything}>
        <a.MayI do="members.invite">
          <p>invite</p>
        </a.MayI>
      </a.MayIProvider>
    );
    const view = a.show(ui(studio));
    await answered();
    expect(shown()).toEqual(["invite"]);

    who = next;
    view.rerender(ui(on));
    expect(shown()).toEqual([]);
  });
});

test("a resource that is not known yet has no answer, and not the provider's", async () => {
  const { MayIProvider, MayI, useMayI, sent, show } = page();
  const loading = undefined as { type: "studio"; id: string } | undefined;
  function ByHand(): ReactNode {
    return <p>{useMayI("plan.change", loading) === undefined ? "no answer" : "an answer"}</p>;
  }
  show(
    <MayIProvider resource={studio} refused={everything}>
      {/* @ts-expect-error under exactOptionalPropertyTypes, which not every app sets */}
      <MayI do="members.invite" on={loading}>
        <p>invite</p>
      </MayI>
      <ByHand />
    </MayIProvider>,
  );
  await answered();
  expect(shown()).toEqual(["no answer"]);
  expect(sent).toHaveLength(0);
});

describe("useMayI", () => {
  test("gives no answer, then the decision with its facts", async () => {
    const { MayIProvider, useMayI, show } = page({ answer: byAction });
    function Domain(): ReactNode {
      const d = useMayI("custom_domain.set");
      if (!d) return <p>no answer</p>;
      if (d.allowed) return <p>form</p>;
      switch (d.reason) {
        case "entitlement":
          return <p>buy {d.entitlement.feature}</p>;
        default:
          return <p>no</p>;
      }
    }
    show(
      <MayIProvider resource={studio} refused={nothing}>
        <Domain />
      </MayIProvider>,
    );
    expect(shown()).toEqual(["no answer"]);

    await answered();
    expect(shown()).toEqual(["buy custom_domain"]);
  });

  test("asks about a resource it names, with no provider", async () => {
    const { useMayI, sent, show } = page();
    function Edit(): ReactNode {
      return <p>{useMayI("project.update", project("p_7"))?.allowed ? "edit" : "read"}</p>;
    }
    show(<Edit />);
    await answered();

    expect(shown()).toEqual(["edit"]);
    expect(sent[0]?.evaluations).toEqual([
      { action: { name: "project.update" }, resource: { type: "project", id: "p_7" } },
    ]);
  });
});

describe("outside React", () => {
  test("an answer a loader asked for is the page's first render, and is not asked for twice", async () => {
    const { MayIProvider, MayI, queries, queryClient, sent, show } = page();
    queryClient.setQueryDefaults(queries.all, { staleTime: 60_000 });
    const asked = queryClient.query({ ...queries.check("plan.change", studio), staleTime: "static" });
    await vi.runAllTimersAsync();
    expect(await asked).toEqual({ allowed: true });

    show(
      <MayIProvider resource={studio} refused={nothing}>
        <MayI do="plan.change">
          <p>change plan</p>
        </MayI>
      </MayIProvider>,
    );
    expect(shown()).toEqual(["change plan"]);

    await answered();
    expect(sent).toHaveLength(1);
  });

  test("a loader is told that there is no answer after asking once", async () => {
    const { queries, queryClient, sent } = page({ answer: () => cannotSay });
    const refused = expect(queryClient.query(queries.check("plan.change", studio))).rejects.toBeInstanceOf(
      NoAnswer,
    );
    await vi.runAllTimersAsync();

    await refused;
    expect(sent).toHaveLength(1);
  });
});
