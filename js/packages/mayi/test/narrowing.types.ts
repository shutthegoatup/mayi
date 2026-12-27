// Checked by the compiler and never run: how a decision narrows.
import {
  type AnyRefusal,
  type Decision,
  type Entitlement,
  type Quota,
  readProblem,
  type Refused,
  type StandardRefusal,
  type Standing,
} from "../src/index.ts";

export function page(d: Decision | undefined): string {
  if (!d) return "no answer";
  if (d.allowed) return "allowed";
  switch (d.reason) {
    case "permission":
      return "not permitted";
    case "scope":
      return d.scope.required;
    case "standing":
      return d.standing.stage;
    case "entitlement":
      return d.entitlement.feature;
    case "quota":
      return `${d.quota.used} of ${d.quota.hardLimit} ${d.quota.name}`;
    default: {
      // Every reason is handled above: what is left is the plain refusal.
      const plain: undefined = d.reason;
      return String(plain);
    }
  }
}

export function factsNeedTheirReason(d: Refused): unknown {
  // @ts-expect-error the facts of a reason are there only once the reason is known
  return d.quota;
}

// True only for identical types, read-only members included.
type Same<A, B> = (<T>() => T extends A ? 1 : 2) extends <T>() => T extends B ? 1 : 2 ? true : false;

export const nothingIsWrittenTo: [
  Same<Decision, Readonly<Decision>>,
  Same<Standing, Readonly<Standing>>,
  Same<Entitlement, Readonly<Entitlement>>,
  Same<Quota, Readonly<Quota>>,
] = [true, true, true, true];

// Types as a generator writes them from an API's schema: only the reasons the app has.
type Generated =
  | { reason: "permission" }
  | { reason: "region"; region: { allowed: string } }
  | { reason: "quota"; quota: { name: string; used: number; hardLimit: number } };

export function own(d: Refused<Generated>): string {
  switch (d.reason) {
    case "permission":
      return "not permitted";
    case "region":
      return d.region.allowed;
    case "quota":
      return d.quota.name;
    // @ts-expect-error not a reason this app has
    case "standing":
      return "";
    default: {
      const plain: undefined = d.reason;
      return String(plain);
    }
  }
}

export const isAnyRefusal: AnyRefusal = {} as Refused<Generated> & { reason: string };
export const standard: Refused = {} as Refused<StandardRefusal>;

export const read: unknown[] = [
  readProblem({}),
  readProblem<Generated>({}, { region: "urn:app:region" }),
  // @ts-expect-error the app has a reason of its own, and the reader is not told of it
  readProblem<Generated>({}),
  // @ts-expect-error every reason of its own is given
  readProblem<Generated>({}, {}),
  // @ts-expect-error mayi's own reasons have mayi's own types
  readProblem<Generated>({}, { region: "urn:app:region", quota: "urn:app:quota" }),
];

export function noAnswerIsNotADecision(): Decision {
  // @ts-expect-error no answer is undefined, never a refusal
  return undefined;
}
