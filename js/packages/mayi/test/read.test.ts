import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, test } from "node:test";

import { type Decision, readDecision, readEvaluations, readProblem } from "../src/index.ts";

interface ReadCase {
  name: string;
  decision?: unknown;
  checks?: number;
  response?: unknown;
  problem?: unknown;
  expect: unknown;
}

interface DecideCase {
  name: string;
  decision: unknown;
  problem?: unknown;
}

function cases<Case>(kind: string): Case[] {
  const path = new URL(`../../../../spec/cases/${kind}.json`, import.meta.url);
  const file = JSON.parse(readFileSync(path, "utf8"));
  assert.equal(file.kind, kind);
  assert.ok(file.cases.length > 0, "no cases");
  return file.cases;
}

// A conclusion as the specification's cases write one.
function conclusion(decision: Decision | undefined): object {
  if (decision === undefined) return { outcome: "no_answer" };
  if (decision.allowed) return { outcome: "allowed" };
  const { allowed: _, ...facts } = decision;
  return { outcome: "refused", ...facts };
}

describe("the specification's read cases", () => {
  for (const c of cases<ReadCase>("read")) {
    test(c.name, () => {
      if ("problem" in c) {
        const refused = readProblem(c.problem);
        assert.deepStrictEqual(refused ? conclusion(refused) : { outcome: "not_mayi" }, c.expect);
      } else if ("response" in c) {
        assert.ok(c.checks !== undefined);
        const read = readEvaluations(c.response, c.checks);
        assert.deepStrictEqual(read.map((d) => conclusion(d)), c.expect);
      } else {
        assert.ok("decision" in c);
        assert.deepStrictEqual(conclusion(readDecision(c.decision)), c.expect);
      }
    });
  }
});

// The Go module writes these decisions and problems byte for byte, so this is what a
// client meets from a mayi server.
describe("what a producer writes for the specification's decide cases", () => {
  for (const c of cases<DecideCase>("decide")) {
    test(c.name, () => {
      const decision = readDecision(c.decision);
      if (c.problem === undefined) {
        assert.ok(decision === undefined || decision.allowed, "a refusal with no problem");
        return;
      }
      assert.ok(decision && !decision.allowed && decision.reason, "a problem for no refusal");
      assert.deepStrictEqual(readProblem(c.problem), decision);
    });
  }
});

describe("a reader", () => {
  const quota = (used: unknown, hardLimit: unknown) => ({
    decision: false,
    context: { reason: "quota", quota: { name: "seats", used, hardLimit } },
  });

  test("reads -0 as the count 0", () => {
    const decision = readDecision(JSON.parse('{"decision":false,"context":{"reason":"quota","quota":{"name":"seats","used":-0,"hardLimit":-0.0}}}'));
    assert.ok(decision && !decision.allowed && decision.reason === "quota");
    assert.ok(Object.is(decision.quota.used, 0) && Object.is(decision.quota.hardLimit, 0));
  });

  test("takes the largest count and nothing past it", () => {
    const largest = Number.MAX_SAFE_INTEGER;
    assert.deepStrictEqual(readDecision(quota(largest, largest)), {
      allowed: false,
      reason: "quota",
      quota: { name: "seats", used: largest, hardLimit: largest },
    });
    for (const no of [largest + 1, Infinity, NaN, -1, 0.5, "5", null, undefined, [5], {}]) {
      assert.deepStrictEqual(readDecision(quota(no, 5)), { allowed: false });
      assert.deepStrictEqual(readDecision(quota(5, no)), { allowed: false });
    }
  });

  test("reads only a value's own members", () => {
    assert.equal(readDecision(Object.create({ decision: true })), undefined);
    const inherited = Object.assign(Object.create({ context: { reason: "permission" } }), { decision: false });
    assert.deepStrictEqual(readDecision(inherited), { allowed: false });
    assert.equal(readProblem(Object.create({ type: "https://shutthegoatup.com/mayi/problems/permission" })), undefined);
  });

  test("gives each check its own answer", () => {
    const read = readEvaluations({ evaluations: [{ decision: true }, { decision: true }] }, 2);
    assert.notEqual(read[0], read[1]);
  });

  test("has no answer for checks it cannot count", () => {
    for (const checks of [0, -1, NaN]) {
      assert.deepStrictEqual(readEvaluations({ evaluations: [{ decision: true }] }, checks), []);
    }
    assert.deepStrictEqual(readEvaluations({ evaluations: [] }, 0), []);
    assert.deepStrictEqual(readEvaluations(null, 2), [undefined, undefined]);
    assert.deepStrictEqual(readEvaluations({ evaluations: { length: 1, 0: { decision: true } } }, 1), [undefined]);
  });
});

describe("a reader told of an app's own reasons", () => {
  type Refusal = { reason: "mfa" } | { reason: "region"; region: { allowed: string } };
  const own = { mfa: "https://app.example/problems/mfa", region: "urn:app:region" };
  const decided = (context: object) => readDecision<Refusal>({ decision: false, context }, own);

  test("reads each with its facts as they were sent", () => {
    assert.deepStrictEqual(decided({ reason: "mfa" }), { allowed: false, reason: "mfa" });
    const region = { allowed: "eu", since: 3 };
    assert.deepStrictEqual(decided({ reason: "region", region, mfa: {} }), { allowed: false, reason: "region", region });
    assert.deepStrictEqual(readEvaluations<Refusal>({ evaluations: [{ decision: false, context: { reason: "mfa" } }] }, 1, own), [
      { allowed: false, reason: "mfa" },
    ]);
  });

  test("reads their problems, and leaves any other to its caller", () => {
    assert.deepStrictEqual(readProblem<Refusal>({ type: "urn:app:region", region: { allowed: "eu" } }, own), {
      allowed: false,
      reason: "region",
      region: { allowed: "eu" },
    });
    assert.deepStrictEqual(readProblem<Refusal>({ type: own.mfa }, own), { allowed: false, reason: "mfa" });
    assert.equal(readProblem<Refusal>({ type: "urn:app:other" }, own), undefined);
    assert.equal(readProblem<Refusal>({ type: "mfa" }, own), undefined);
    // mayi's types are mayi's, whatever the app calls its own.
    assert.deepStrictEqual(readProblem<Refusal>({ type: "https://shutthegoatup.com/mayi/problems/mfa" }, own), { allowed: false });
    assert.equal(readProblem({ type: "urn:app:region" }), undefined);
  });

  test("takes a reason it was not told of as a plain refusal", () => {
    for (const reason of ["other", "toString", "__proto__", "constructor", "", 1]) {
      assert.deepStrictEqual(decided({ reason, [String(reason)]: { allowed: true } }), { allowed: false });
    }
  });

  test("is not made to allow by its facts", () => {
    const facts = JSON.parse('{"reason":"region","region":{"allowed":true,"__proto__":{"allowed":true}}}');
    assert.equal(decided(facts)?.allowed, false);
  });
});
