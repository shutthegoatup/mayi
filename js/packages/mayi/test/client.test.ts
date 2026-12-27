import assert from "node:assert/strict";
import { AsyncLocalStorage } from "node:async_hooks";
import { readFileSync } from "node:fs";
import { describe, test } from "node:test";

import { createClient, type Decision, type Fetch, NoAnswer, readDecision, refusalIn } from "../src/index.ts";
import { catalogue } from "./catalogue.gen.ts";

interface Check {
  action: { name: string };
  resource: { type: string; id: string };
}

interface Sent {
  url: string;
  init: Parameters<Fetch>[1];
  subject: unknown;
  evaluations: Check[];
}

const u42 = { type: "user", id: "u_42" };
const yes = { decision: true };
const seatsFull = {
  decision: false,
  context: { reason: "quota", quota: { name: "seats", used: 5, hardLimit: 5 } },
};
const cannotSay = { decision: false, context: { error: { message: "no answer" } } };

// A decision point that answers each check with what `answer` gives, and keeps what it was sent.
function server(answer: (check: Check, request: number) => unknown = () => yes) {
  const sent: Sent[] = [];
  const fetch: Fetch = async (url, init) => {
    const body = JSON.parse(init.body);
    const request = sent.push({ url, init, subject: body.subject, evaluations: body.evaluations }) - 1;
    return {
      status: 200,
      json: async () => ({ evaluations: body.evaluations.map((check: Check) => answer(check, request)) }),
    };
  };
  return { sent, fetch };
}

function client(fetch: Fetch, more: { maxEvaluations?: number; subject?: () => typeof u42 | undefined } = {}) {
  return createClient({ catalogue, url: "/access/v1/evaluations", subject: () => u42, fetch, ...more });
}

const studio = (id: string) => ({ type: "studio", id }) as const;

async function noAnswer(check: Promise<Decision>): Promise<NoAnswer> {
  const outcome = await check.then(
    (decision) => decision,
    (error: unknown) => error,
  );
  assert.ok(outcome instanceof NoAnswer, `wanted no answer, got ${JSON.stringify(outcome)}`);
  assert.equal(outcome.name, "NoAnswer");
  return outcome;
}

describe("one request for many checks", () => {
  test("twenty-five checks made together are one request, each with its own answer", async () => {
    const { sent, fetch } = server((check) => (Number(check.resource.id) % 2 ? seatsFull : yes));
    const mayi = client(fetch);
    const answers = await Promise.all(
      Array.from({ length: 25 }, (_, i) => mayi.check("members.invite", studio(String(i)))),
    );
    // Time for anything else that was scheduled to run.
    await new Promise((done) => setTimeout(done, 5));

    assert.equal(sent.length, 1);
    assert.deepStrictEqual(sent[0]?.subject, u42);
    assert.deepStrictEqual(
      sent[0]?.evaluations.map((e) => e.resource.id),
      Array.from({ length: 25 }, (_, i) => String(i)),
    );
    answers.forEach((answer, i) => assert.deepStrictEqual(answer, readDecision(i % 2 ? seatsFull : yes), `check ${i}`));
  });

  test("what is sent is an AuthZEN evaluations request and nothing more", async () => {
    const { sent, fetch } = server();
    const mayi = createClient({
      catalogue,
      url: "https://app.example/access/v1/evaluations",
      subject: () => ({ ...u42, properties: { role: "owner" } }),
      fetch,
    });
    const resource = { type: "studio", id: "st_9", properties: { owner: "u_42" } } as const;
    await mayi.check("members.invite", resource);

    assert.equal(sent[0]?.url, "https://app.example/access/v1/evaluations");
    assert.deepStrictEqual(sent[0]?.init, {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: '{"subject":{"type":"user","id":"u_42"},"evaluations":[{"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}]}',
    });
  });

  test("the same check asked twice is sent once and answered twice", async () => {
    const { sent, fetch } = server(() => seatsFull);
    const mayi = client(fetch);
    const answers = await Promise.all([
      mayi.check("members.invite", studio("st_9")),
      mayi.check("plan.change", studio("st_9")),
      mayi.check("members.invite", studio("st_9")),
      mayi.check("members.invite", studio("st_10")),
    ]);

    assert.deepStrictEqual(
      sent.map((s) => s.evaluations.map((e) => `${e.action.name} ${e.resource.id}`)),
      [["members.invite st_9", "plan.change st_9", "members.invite st_10"]],
    );
    assert.equal(answers.length, 4);
    for (const answer of answers) assert.deepStrictEqual(answer, readDecision(seatsFull));
  });

  test("checks made later are another request", async () => {
    const { sent, fetch } = server();
    const mayi = client(fetch);
    await mayi.check("members.invite", studio("st_9"));
    await Promise.all([mayi.check("members.invite", studio("st_9")), mayi.check("plan.change", studio("st_9"))]);

    assert.deepStrictEqual(
      sent.map((s) => s.evaluations.length),
      [1, 2],
    );
  });

  test("more checks than the server takes at once go as several requests", async () => {
    const { sent, fetch } = server();
    const mayi = client(fetch, { maxEvaluations: 10 });
    await Promise.all(Array.from({ length: 25 }, (_, i) => mayi.check("members.invite", studio(String(i)))));

    assert.deepStrictEqual(
      sent.map((s) => s.evaluations.length),
      [10, 10, 5],
    );
    assert.deepStrictEqual(
      sent.flatMap((s) => s.evaluations.map((e) => e.resource.id)),
      Array.from({ length: 25 }, (_, i) => String(i)),
    );
  });

  test("by default a hundred checks are one request and a hundred and one are two", async () => {
    const { sent, fetch } = server();
    const mayi = client(fetch);
    await Promise.all(Array.from({ length: 100 }, (_, i) => mayi.check("members.invite", studio(String(i)))));
    await Promise.all(Array.from({ length: 101 }, (_, i) => mayi.check("members.invite", studio(String(i)))));

    assert.deepStrictEqual(
      sent.map((s) => s.evaluations.length),
      [100, 100, 1],
    );
  });

  test("a request that fails takes only its own checks' answers with it", async () => {
    const { sent, fetch } = server();
    let request = 0;
    const second: Fetch = (url, init) =>
      request++ === 1 ? Promise.resolve({ status: 500, json: async () => ({}) }) : fetch(url, init);
    const mayi = client(second, { maxEvaluations: 10 });
    const outcomes = await Promise.allSettled(
      Array.from({ length: 25 }, (_, i) => mayi.check("members.invite", studio(String(i)))),
    );

    assert.equal(sent.length, 2);
    outcomes.forEach((outcome, i) => {
      if (i >= 10 && i < 20) {
        assert.ok(outcome.status === "rejected" && outcome.reason instanceof NoAnswer, `check ${i}`);
      } else {
        assert.deepStrictEqual(outcome, { status: "fulfilled", value: { allowed: true } }, `check ${i}`);
      }
    });
  });
});

describe("no answer", () => {
  test("a check the server cannot answer has none, and the checks beside it keep theirs", async () => {
    const { fetch } = server((check) => (check.action.name === "plan.change" ? cannotSay : seatsFull));
    const mayi = client(fetch);
    const invite = mayi.check("members.invite", studio("st_9"));
    const change = mayi.check("plan.change", studio("st_9"));

    assert.deepStrictEqual(await invite, readDecision(seatsFull));
    const error = await noAnswer(change);
    assert.equal(error.cause, undefined);
    assert.match(error.message, /plan\.change/);
  });

  const refusal = { type: "https://shutthegoatup.com/mayi/problems/permission", title: "Not permitted", status: 403 };
  const failures: Record<string, Fetch> = {
    "a 400": async () => ({ status: 400, json: async () => ({ evaluations: [yes] }) }),
    "a 401": async () => ({ status: 401, json: async () => ({ evaluations: [yes] }) }),
    "a 403 that is a mayi problem": async () => ({ status: 403, json: async () => refusal }),
    "a 413": async () => ({ status: 413, json: async () => ({ evaluations: [yes] }) }),
    "a 500": async () => ({ status: 500, json: async () => ({ evaluations: [yes] }) }),
    "a 204": async () => ({ status: 204, json: async () => ({ evaluations: [yes] }) }),
    "a 201": async () => ({ status: 201, json: async () => ({ evaluations: [yes] }) }),
    "a request that never arrives": async () => {
      throw new TypeError("fetch failed");
    },
    "a body that is not JSON": async () => ({
      status: 200,
      json: async () => {
        throw new SyntaxError("Unexpected token <");
      },
    }),
  };
  for (const [name, fetch] of Object.entries(failures)) {
    test(`${name} answers nothing, and says why`, async () => {
      const error = await noAnswer(client(fetch).check("members.invite", studio("st_9")));
      assert.ok(error.cause instanceof Error, "the cause is kept");
    });
  }

  const unreadable: Record<string, unknown> = {
    "one decision where a list was asked for": yes,
    "more answers than checks": { evaluations: [yes, yes] },
    "no answers": { evaluations: [] },
    "a list": [yes],
    "nothing": null,
    "an answer that is not a decision": { evaluations: [{ decision: "true" }] },
  };
  for (const [name, body] of Object.entries(unreadable)) {
    test(`${name} is no answer`, async () => {
      const fetch: Fetch = async () => ({ status: 200, json: async () => body });
      await noAnswer(client(fetch).check("members.invite", studio("st_9")));
    });
  }

  test("with nobody signed in nothing is sent", async () => {
    const { sent, fetch } = server();
    const mayi = client(fetch, { subject: () => undefined });
    const error = await noAnswer(mayi.check("members.invite", studio("st_9")));

    assert.equal(sent.length, 0);
    assert.match(String((error.cause as Error).message), /nobody is signed in/);
  });

  test("a session that cannot be read is no answer", async () => {
    const { sent, fetch } = server();
    const broken = new Error("the session store is gone");
    const mayi = client(fetch, {
      subject: () => {
        throw broken;
      },
    });
    const error = await noAnswer(mayi.check("members.invite", studio("st_9")));

    assert.equal(sent.length, 0);
    assert.equal(error.cause, broken);
  });

  test("checks made together for two people are a request each, sent as the one it is for", async () => {
    const session = new AsyncLocalStorage<typeof u42>();
    const u7 = { type: "user", id: "u_7" };
    const { sent, fetch } = server();
    const sentAs: unknown[] = [];
    const asSession: Fetch = async (url, init) => {
      sentAs.push(session.getStore());
      const theirs = JSON.parse(init.body).subject.id === u42.id;
      const response = await fetch(url, init);
      return theirs ? response : { status: 200, json: async () => ({ evaluations: [seatsFull] }) };
    };
    const mayi = client(asSession, { subject: () => session.getStore() });
    const ask = () => mayi.check("members.invite", studio("st_9"));
    const [first, second] = await Promise.all([session.run(u42, ask), session.run(u7, ask)]);

    assert.deepStrictEqual(first, { allowed: true });
    assert.deepStrictEqual(second, readDecision(seatsFull));
    assert.deepStrictEqual(sent.map((s) => s.subject), [u42, u7]);
    assert.deepStrictEqual(sentAs, [u42, u7]);
  });

  test("a check is for the person signed in when it was made, not when it goes", async () => {
    const { sent, fetch } = server();
    const person = { ...u42 };
    const mayi = client(fetch, { subject: () => person });
    const first = mayi.check("members.invite", studio("st_9"));
    person.id = "u_7"; // The same object, changed in place.
    await first;
    await mayi.check("members.invite", studio("st_9"));

    assert.deepStrictEqual(sent.map((s) => s.subject), [u42, { type: "user", id: "u_7" }]);
  });

  test("the person is whoever is signed in when the check is made", async () => {
    const { sent, fetch } = server();
    let person = u42;
    const mayi = client(fetch, { subject: () => person });
    await mayi.check("members.invite", studio("st_9"));
    person = { type: "user", id: "u_7" };
    assert.deepStrictEqual(mayi.subject(), person);
    await mayi.check("members.invite", studio("st_9"));

    assert.deepStrictEqual(
      sent.map((s) => s.subject),
      [u42, { type: "user", id: "u_7" }],
    );
  });
});

describe("a check the catalogue cannot make", () => {
  const notAnAction = /^mayi: \S+ is not an action in the catalogue$/;
  const mistakes: Record<string, [string, { type: string; id: string }, RegExp]> = {
    "an action it does not hold": ["members.remove", studio("st_9"), notAnAction],
    "a resource of another type": [
      "members.invite",
      { type: "project", id: "p_7" },
      /^mayi: members\.invite is done to a studio, not a project$/,
    ],
    "a name every object has": ["toString", studio("st_9"), notAnAction],
    "the name of a prototype": ["__proto__", studio("st_9"), notAnAction],
    "a resource with no id": [
      "members.invite",
      { type: "studio" } as never,
      /^mayi: the studio that members\.invite is done to has no id$/,
    ],
    "a resource whose id is a number": ["members.invite", { type: "studio", id: 9 } as never, /has no id$/],
    "a resource whose id is empty": ["members.invite", studio(""), /has no id$/],
  };
  for (const [name, [action, resource, message]] of Object.entries(mistakes)) {
    test(`${name} is a mistake, not a question`, async () => {
      const { sent, fetch } = server();
      const mayi = client(fetch);
      await assert.rejects(mayi.check(action as "members.invite", resource as ReturnType<typeof studio>), (error) => {
        assert.ok(error instanceof TypeError);
        assert.match(error.message, message);
        return true;
      });
      // A tick later, nothing has gone.
      await new Promise((done) => setTimeout(done, 5));
      assert.equal(sent.length, 0);
    });
  }

  test("a mistake does not hold up the checks beside it", async () => {
    const { sent, fetch } = server();
    const mayi = client(fetch);
    const wrong = mayi.check("members.remove" as "members.invite", studio("st_9"));
    const noId = mayi.check("members.invite", { type: "studio", id: undefined } as never);
    const right = mayi.check("members.invite", studio("st_9"));

    await assert.rejects(wrong, TypeError);
    await assert.rejects(noId, TypeError);
    assert.deepStrictEqual(await right, { allowed: true });
    assert.equal(sent.length, 1);
  });

  for (const maxEvaluations of [0, -1, 1.5, Number.NaN, Number.POSITIVE_INFINITY]) {
    test(`a limit of ${maxEvaluations} checks is refused`, () => {
      assert.throws(() => client(server().fetch, { maxEvaluations }), TypeError);
    });
  }
});

describe("the specification's decide cases, asked through a client", () => {
  const file = JSON.parse(readFileSync(new URL("../../../../spec/cases/decide.json", import.meta.url), "utf8"));

  test("the generated catalogue is the specification's", () => {
    const declared = Object.fromEntries(file.catalogue.map((a: { name: string; resource: string }) => [a.name, a.resource]));
    assert.deepStrictEqual({ ...catalogue }, declared);
    assert.deepStrictEqual(Object.keys(catalogue), Object.keys(declared));
  });

  interface DecideCase {
    name: string;
    asked: { action: string; resource: { type: string; id: string } };
    decision: unknown;
  }
  for (const c of file.cases as DecideCase[]) {
    const known = Object.hasOwn(catalogue, c.asked.action);
    const rightType = known && catalogue[c.asked.action as keyof typeof catalogue] === c.asked.resource.type;
    test(c.name, async () => {
      const { sent, fetch } = server(() => c.decision);
      const check = client(fetch).check(c.asked.action as "members.invite", c.asked.resource as ReturnType<typeof studio>);
      if (!rightType) {
        // The server has no answer to these; the client does not ask.
        assert.equal(readDecision(c.decision), undefined);
        await assert.rejects(check, TypeError);
        return;
      }
      const expected = readDecision(c.decision);
      if (expected) assert.deepStrictEqual(await check, expected);
      else await noAnswer(check);
      assert.equal(sent.length, 1);
    });
  }
});

describe("the platform's fetch", () => {
  test("is the one in place when the request goes", async (t) => {
    const { sent, fetch } = server();
    const mayi = createClient({ catalogue, url: "/access/v1/evaluations", subject: () => u42 });
    t.mock.method(globalThis, "fetch", (url: string, init: Parameters<Fetch>[1]) => fetch(url, init));

    assert.deepStrictEqual(await mayi.check("members.invite", studio("st_9")), { allowed: true });
    assert.equal(sent.length, 1);
  });
});

describe("a refusal in an API response", () => {
  const quota = {
    type: "https://shutthegoatup.com/mayi/problems/quota",
    title: "Limit reached",
    status: 403,
    quota: { name: "seats", used: 5, hardLimit: 5 },
  };
  const problem = (body: unknown, contentType: string | null = "application/problem+json", status = 403) =>
    new Response(typeof body === "string" ? body : JSON.stringify(body), {
      status,
      headers: contentType === null ? {} : { "Content-Type": contentType },
    });

  test("is read from a mayi problem, whatever its status", async () => {
    const expected = { allowed: false, reason: "quota", quota: { name: "seats", used: 5, hardLimit: 5 } };
    assert.deepStrictEqual(await refusalIn(problem(quota)), expected);
    assert.deepStrictEqual(await refusalIn(problem(quota, "application/problem+json; charset=utf-8")), expected);
    assert.deepStrictEqual(await refusalIn(problem(quota, "Application/Problem+JSON")), expected);
    assert.deepStrictEqual(await refusalIn(problem(quota, "application/problem+json", 402)), expected);
  });

  test("is not read from anything else", async () => {
    const other = { type: "https://example.com/problems/out-of-credit", title: "Out of credit", status: 403 };
    assert.equal(await refusalIn(problem(other)), undefined);
    assert.equal(await refusalIn(problem({ type: "about:blank", status: 403 })), undefined);
    assert.equal(await refusalIn(problem(quota, "application/json")), undefined);
    assert.equal(await refusalIn(problem(quota, "text/plain")), undefined);
    assert.equal(await refusalIn(problem(quota, null)), undefined);
    assert.equal(await refusalIn(problem("<html>", "application/problem+json")), undefined);
    assert.equal(await refusalIn(problem("", "application/problem+json")), undefined);
    assert.equal(await refusalIn(new Response(null, { status: 204 })), undefined);
  });

  test("leaves the body for the caller to read", async () => {
    const response = problem(quota);
    await refusalIn(response);
    assert.deepStrictEqual(await response.json(), quota);
  });
});

test("a client reads the app's own reasons, and refuses a name that is taken", async () => {
  type Refusal = { reason: "permission" } | { reason: "mfa" };
  const options = { catalogue, url: "/", subject: () => ({ type: "user", id: "u_42" }) };
  const answers = [{ reason: "mfa" }, { reason: "region" }];
  const mayi = createClient<typeof catalogue, Refusal>({
    ...options,
    reasons: { mfa: "urn:app:mfa" },
    fetch: async () => ({
      status: 200,
      json: async () => ({ evaluations: answers.map((context) => ({ decision: false, context })) }),
    }),
  });
  assert.deepStrictEqual(
    await Promise.all([
      mayi.check("plan.change", { type: "studio", id: "st_9" }),
      mayi.check("invoice.pay", { type: "studio", id: "st_9" }),
    ]),
    [{ allowed: false, reason: "mfa" }, { allowed: false }],
  );
  for (const name of ["children", "allowed", "quota"]) {
    const reasons = { [name]: "urn:app:x" } as never;
    assert.throws(() => createClient<typeof catalogue, Refusal>({ ...options, reasons }), TypeError);
  }
});
