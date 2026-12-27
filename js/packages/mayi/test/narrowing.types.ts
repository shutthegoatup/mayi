// Checked by the compiler and never run: how a decision narrows.
import type { Decision, Entitlement, Quota, Refused, Standing } from "../src/index.ts";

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

export function noAnswerIsNotADecision(): Decision {
  // @ts-expect-error no answer is undefined, never a refusal
  return undefined;
}
