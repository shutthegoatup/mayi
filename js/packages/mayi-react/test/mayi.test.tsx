import { createClient, type Fetch, NoAnswer, refusalIn, type Subject } from "@shutthegoatup/mayi";
import { keepPreviousData, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { Component, memo, type ReactNode, useState } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { catalogue } from "../../mayi/test/catalogue.gen.ts";
import { createMayI, type Options, type RefusedFor } from "../src/index.ts";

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
const notTheirs = { decision: false, context: { reason: "permission" } };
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

const everything = {
  permission: <p>ask an owner</p>,
  standing: ({ standing }: RefusedFor<"standing">) => <p>pay: {standing.stage}</p>,
  entitlement: ({ entitlement }: RefusedFor<"entitlement">) => <p>buy {entitlement.feature}</p>,
  quota: ({ quota }: RefusedFor<"quota">) => (
    <p>
      {quota.used} of {quota.hardLimit} {quota.name}
    </p>
  ),
};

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
  options,
}: {
  answer?: (check: Check) => unknown;
  who?: () => Subject | undefined;
  options?: Options | undefined;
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

  return { ...createMayI(client, "studio", options), sent, queryClient, show };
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
      <MayIProvider resource={studio}>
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
  test("what the check gives for its reason, with its facts, and never the children", async () => {
    const { MayIProvider, MayI, show } = page({ answer: byAction });
    show(
      <MayIProvider resource={studio}>
        <MayI do="plan.change" {...everything}>
          <p>change plan</p>
        </MayI>
        <MayI do="export.create" {...everything}>
          <p>export</p>
        </MayI>
        <MayI do="custom_domain.set" {...everything}>
          <p>set domain</p>
        </MayI>
        <MayI do="members.invite" {...everything}>
          <p>invite</p>
        </MayI>
        <MayI do="support.call" {...everything}>
          <p>call</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(shown()).toEqual(["ask an owner", "pay: read_only", "buy custom_domain", "5 of 5 seats", "call"]);
  });

  test("nothing, for a reason the check gives nothing for", async () => {
    const { MayIProvider, MayI, show } = page({ answer: byAction });
    show(
      <MayIProvider resource={studio}>
        <MayI do="members.invite">
          <p>invite</p>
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

    expect(shown()).toEqual([]);
  });

  test.each([
    ["no reason", { decision: false }],
    ["a reason this build does not know", { decision: false, context: { reason: "region" } }],
    ["a reason without its facts", { decision: false, context: { reason: "quota" } }],
  ])("nothing, for a refusal with %s", async (_, plain) => {
    const { MayIProvider, MayI, sent, show } = page({ answer: () => plain });
    show(
      <MayIProvider resource={studio}>
        <MayI do="members.invite" {...everything}>
          <p>invite</p>
        </MayI>
      </MayIProvider>,
    );
    await answered();

    expect(sent).toHaveLength(1);
    expect(shown()).toEqual([]);
  });
});

test("a function given for a reason may use hooks", async () => {
  const { MayI, show } = page({ answer: byAction });
  function useWords({ quota }: RefusedFor<"quota">): ReactNode {
    const [words] = useState("all taken");
    return (
      <p>
        {quota.name} {words}
      </p>
    );
  }
  show(<MayI do="members.invite" on={studio} quota={useWords} />);
  await answered();

  expect(shown()).toEqual(["seats all taken"]);
});

test("an app's own reason shows what the check gives for it, and one it was not told of nothing", async () => {
  type Refusal = { reason: "permission" } | { reason: "mfa" } | { reason: "region"; region: { allowed: string } };
  const contexts: Record<string, object> = {
    "members.invite": { reason: "region", region: { allowed: "eu" } },
    "plan.change": { reason: "mfa" },
    "export.create": { reason: "children" },
    "support.call": { reason: "toString" },
  };
  const client = createClient<typeof catalogue, Refusal>({
    catalogue,
    url: "/",
    subject: () => u42,
    reasons: { mfa: "urn:app:mfa", region: "urn:app:region" },
    fetch: async (_url, init) => {
      const { evaluations }: Sent = JSON.parse(init.body);
      const answers = evaluations.map((check) => ({ decision: false, context: contexts[check.action.name] }));
      return { status: 200, json: async () => ({ evaluations: answers }) };
    },
  });
  const { MayI } = createMayI(client, "studio");
  const { show } = page();
  const shows = { mfa: <p>confirm</p>, region: (d: { region: { allowed: string } }) => <p>only {d.region.allowed}</p> };
  show(
    <>
      {(["members.invite", "plan.change", "export.create", "support.call"] as const).map((action) => (
        <MayI key={action} do={action} on={studio} {...shows}>
          <p>the children</p>
        </MayI>
      ))}
    </>,
  );
  await answered();

  expect(shown()).toEqual(["only eu", "confirm"]);
});

test("needs no provider when the check names its resource", async () => {
  const { MayI, sent, show } = page({ answer: byAction });
  show(
    <MayI do="members.invite" on={studio} {...everything}>
      <p>invite</p>
    </MayI>,
  );
  await answered();

  expect(shown()).toEqual(["5 of 5 seats"]);
  expect(sent[0]?.evaluations).toEqual([{ action: { name: "members.invite" }, resource: studio }]);
});

describe("no answer", () => {
  const invite = ({ MayI }: ReturnType<typeof page>) => (
    <MayI do="members.invite" on={studio} {...everything}>
      <p>invite</p>
    </MayI>
  );

  test.each([
    { noAnswer: undefined, meanwhile: [] },
    { noAnswer: "hide", meanwhile: [] },
    { noAnswer: "show", meanwhile: ["invite"] },
  ] as const)("shows $meanwhile until the answer comes, with noAnswer $noAnswer", async ({ noAnswer, meanwhile }) => {
    const a = page({ options: noAnswer && { noAnswer } });
    a.show(invite(a));
    expect(shown()).toEqual(meanwhile);

    await answered();
    expect(shown()).toEqual(["invite"]);
  });

  test("from a server that cannot say is neither a yes nor a refusal, and is asked for three times more", async () => {
    const a = page({ answer: () => cannotSay, options: { noAnswer: "show" } });
    a.show(invite(a));
    await answered();

    expect(a.sent).toHaveLength(4);
    expect(shown()).toEqual(["invite"]);
  });

  test("is all there is while nobody is signed in, and nothing is asked", async () => {
    const a = page({ who: () => undefined, options: { noAnswer: "show" } });
    a.show(invite(a));
    await answered();

    expect(a.sent).toHaveLength(0);
    const { queryKey } = a.queries.check("members.invite", studio);
    expect(a.queryClient.getQueryState(queryKey)?.fetchFailureCount).toBe(0);
    expect(shown()).toEqual(["invite"]);
  });

  test("does not take away an answer the page already has", async () => {
    let down = false;
    const a = page({ answer: () => (down ? cannotSay : seatsFull) });
    a.show(invite(a));
    await answered();
    expect(shown()).toEqual(["5 of 5 seats"]);

    down = true;
    void a.queryClient.invalidateQueries({ queryKey: a.queries.all });
    await answered();

    expect(a.sent).toHaveLength(5);
    expect(shown()).toEqual(["5 of 5 seats"]);
  });
});

describe("a check the page wrote wrongly", () => {
  test("is thrown at once, not asked and not asked again", async () => {
    const { MayIProvider, MayI, queries, queryClient, sent, show } = page({ options: { noAnswer: "show" } });
    show(
      <MayIProvider resource={studio}>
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

  test("is thrown when it names no resource and has no provider to fall back on", () => {
    const { MayI, useMayI, show } = page();
    function Bare(): ReactNode {
      return useMayI("plan.change")?.allowed ? <p>change plan</p> : null;
    }
    show(<MayI do="plan.change" />);
    show(<Bare />);

    expect(shown()).toEqual([
      "caught Error: mayi: plan.change names no resource and has no <MayIProvider> above it",
      "caught Error: mayi: plan.change names no resource and has no <MayIProvider> above it",
    ]);
  });

  test("is thrown when the provider's resource is not of the type checks fall back on", () => {
    const { MayIProvider, show } = page();
    // @ts-expect-error the provider's resource is a studio
    show(<MayIProvider resource={project("p_7")} />);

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
      <MayIProvider resource={studio}>
        <MayI do="members.invite" {...everything}>
          <p>invite</p>
        </MayI>
        <MayI do="plan.change" {...everything}>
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
        <MayI do="members.invite" {...everything}>
          <p>invite</p>
        </MayI>
      );
    });
    return function Page(): ReactNode {
      return (
        <MayIProvider resource={studio}>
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
      <a.MayIProvider resource={resource}>
        <a.MayI do="members.invite" {...everything}>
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
    <MayIProvider resource={studio}>
      <MayI do="members.invite" on={loading} {...everything}>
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
      <MayIProvider resource={studio}>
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
      <MayIProvider resource={studio}>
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
