/** The reasons mayi has. An app may add its own: see {@link OwnReasons}. */
export type Reason = "permission" | "scope" | "standing" | "entitlement" | "quota";

/** The scope the caller's token does not hold. */
export interface Scope {
  readonly required: string;
}

/** The billing stage that refused the check, as the app's own policy names it. */
export interface Standing {
  readonly stage: string;
}

/** The feature the plan does not include. */
export interface Entitlement {
  readonly feature: string;
}

/** The limit that is used up, with members named as RFC 9425 names them. */
export interface Quota {
  readonly name: string;
  readonly used: number;
  readonly hardLimit: number;
}

export interface Allowed {
  readonly allowed: true;
}

/** What a server says of a refusal: the reason and, in a member of that name, its facts. */
export interface AnyRefusal {
  readonly reason: string;
}

/** mayi's own refusals. An app with reasons of its own adds them: `StandardRefusal | { reason: "mfa" }`. */
export type StandardRefusal =
  | { readonly reason: "permission" }
  | { readonly reason: "scope"; readonly scope: Scope }
  | { readonly reason: "standing"; readonly standing: Standing }
  | { readonly reason: "entitlement"; readonly entitlement: Entitlement }
  | { readonly reason: "quota"; readonly quota: Quota };

/**
 * The reasons of `R` that are the app's own, each with the `type` of the problem that
 * refuses a request for it. A reader told of no reason but mayi's takes any other as a
 * plain refusal.
 */
export type OwnReasons<R extends AnyRefusal> = {
  readonly [K in Exclude<R["reason"], Reason>]: string;
};

type RefusedAs<R extends AnyRefusal> = R extends unknown
  ? { readonly [K in keyof R | "allowed"]: K extends keyof R ? R[K] : false }
  : never;

/**
 * A refusal, with the facts of its reason. One with no reason is plain: the reader knows
 * only that the answer is no, so there is nothing to pay for, buy or free up.
 */
export type Refused<R extends AnyRefusal = StandardRefusal> =
  | RefusedAs<R>
  | { readonly allowed: false; readonly reason?: undefined };

/** The answer to a check. No answer is `undefined`: neither yes nor no. */
export type Decision<R extends AnyRefusal = StandardRefusal> = Allowed | Refused<R>;

const problems = "https://shutthegoatup.com/mayi/problems/";

function isObject(value: unknown): value is object {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// Own members only, so nothing added to a prototype can answer a check.
function member(of: object, name: string): unknown {
  return Object.hasOwn(of, name) ? (of as Record<string, unknown>)[name] : undefined;
}

function isName(value: unknown): value is string {
  return typeof value === "string" && value !== "";
}

function count(value: unknown): number | undefined {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) return undefined;
  // JSON can carry -0, which is the count 0.
  return value + 0;
}

type Told = Readonly<Record<string, string>>;

function refusal(reason: unknown, holder: object, own: Told): Refused<AnyRefusal> {
  switch (reason) {
    case "permission":
      return { allowed: false, reason };
    case "scope": {
      const facts = member(holder, "scope");
      const required = isObject(facts) ? member(facts, "required") : undefined;
      if (isName(required)) return { allowed: false, reason, scope: { required } } as Refused<AnyRefusal>;
      break;
    }
    case "standing": {
      const facts = member(holder, "standing");
      const stage = isObject(facts) ? member(facts, "stage") : undefined;
      if (isName(stage)) return { allowed: false, reason, standing: { stage } } as Refused<AnyRefusal>;
      break;
    }
    case "entitlement": {
      const facts = member(holder, "entitlement");
      const feature = isObject(facts) ? member(facts, "feature") : undefined;
      if (isName(feature)) return { allowed: false, reason, entitlement: { feature } } as Refused<AnyRefusal>;
      break;
    }
    case "quota": {
      const facts = member(holder, "quota");
      if (!isObject(facts)) break;
      const name = member(facts, "name");
      const used = count(member(facts, "used"));
      const hardLimit = count(member(facts, "hardLimit"));
      if (isName(name) && used !== undefined && hardLimit !== undefined) {
        return { allowed: false, reason, quota: { name, used, hardLimit } } as Refused<AnyRefusal>;
      }
      break;
    }
    default: {
      if (typeof reason !== "string" || !Object.hasOwn(own, reason)) break;
      const facts = member(holder, reason);
      return { ...(isObject(facts) && { [reason]: facts }), allowed: false, reason };
    }
  }
  return { allowed: false };
}

/**
 * Reads an AuthZEN decision. It is allowed only if `decision` is `true`, has no answer if
 * it is malformed or carries an error, and is otherwise refused: for one of mayi's reasons if
 * its facts are well formed, for one of `own` with its facts as they were sent, and plainly
 * for anything else.
 */
export function readDecision<R extends AnyRefusal = StandardRefusal>(
  value: unknown,
  ...own: Own<R>
): Decision<R> | undefined {
  if (!isObject(value)) return undefined;
  const decision = member(value, "decision");
  if (decision === true) return { allowed: true };
  if (decision !== false) return undefined;
  const context = member(value, "context");
  if (!isObject(context)) return { allowed: false };
  if (isObject(member(context, "error"))) return undefined;
  return refusal(member(context, "reason"), context, own[0] ?? {}) as Refused<R>;
}

/** The last argument of a reader: needed when `R` has reasons that are not mayi's. */
export type Own<R extends AnyRefusal> = [Exclude<R["reason"], Reason>] extends [never]
  ? [own?: Readonly<Record<string, never>> | undefined]
  : [own: OwnReasons<R>];

/**
 * Reads an AuthZEN Evaluations response to so many checks, in the order they were asked.
 * A response that does not answer exactly that many has no answer for any of them.
 */
export function readEvaluations<R extends AnyRefusal = StandardRefusal>(
  response: unknown,
  checks: number,
  ...own: Own<R>
): (Decision<R> | undefined)[] {
  const items = isObject(response) ? member(response, "evaluations") : undefined;
  if (!Array.isArray(items) || items.length !== checks) {
    return Array.from({ length: checks }, () => undefined);
  }
  return items.map((item) => readDecision<R>(item, ...own));
}

/**
 * Reads the body of a refused request. It is a refusal if it is a mayi problem or one of
 * `own`, plain when it is mayi's and its reason or facts are not ones this reader knows, and
 * `undefined` if the problem is the caller's to handle. The status and title are not
 * consulted.
 */
export function readProblem<R extends AnyRefusal = StandardRefusal>(
  body: unknown,
  ...own: Own<R>
): Refused<R> | undefined {
  if (!isObject(body)) return undefined;
  const type = member(body, "type");
  if (typeof type !== "string") return undefined;
  const told: Told = own[0] ?? {};
  if (type.startsWith(problems)) return refusal(type.slice(problems.length), body, {}) as Refused<R>;
  const reason = Object.keys(told).find((name) => told[name] === type);
  return reason === undefined ? undefined : (refusal(reason, body, told) as Refused<R>);
}
