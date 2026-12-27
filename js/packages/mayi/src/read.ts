/** Why a check was refused: the first of the five that fails, in this order. */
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

/**
 * A refusal, with the facts of its reason. One with no reason is plain: the reader knows
 * only that the answer is no, so there is nothing to pay for, buy or free up.
 */
export type Refused =
  | { readonly allowed: false; readonly reason: "permission" }
  | { readonly allowed: false; readonly reason: "scope"; readonly scope: Scope }
  | { readonly allowed: false; readonly reason: "standing"; readonly standing: Standing }
  | { readonly allowed: false; readonly reason: "entitlement"; readonly entitlement: Entitlement }
  | { readonly allowed: false; readonly reason: "quota"; readonly quota: Quota }
  | { readonly allowed: false; readonly reason?: undefined };

/** The answer to a check. No answer is `undefined`: neither yes nor no. */
export type Decision = Allowed | Refused;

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

// A scope-token of RFC 6749: "a b" would be two scopes to whoever asks for it.
function isScope(value: unknown): value is string {
  return typeof value === "string" && /^[\x21\x23-\x5B\x5D-\x7E]+$/.test(value);
}

function count(value: unknown): number | undefined {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) return undefined;
  // JSON can carry -0, which is the count 0.
  return value + 0;
}

function refusal(reason: unknown, holder: object): Refused {
  switch (reason) {
    case "permission":
      return { allowed: false, reason };
    case "scope": {
      const facts = member(holder, "scope");
      const required = isObject(facts) ? member(facts, "required") : undefined;
      if (isScope(required)) return { allowed: false, reason, scope: { required } };
      break;
    }
    case "standing": {
      const facts = member(holder, "standing");
      const stage = isObject(facts) ? member(facts, "stage") : undefined;
      if (isName(stage)) return { allowed: false, reason, standing: { stage } };
      break;
    }
    case "entitlement": {
      const facts = member(holder, "entitlement");
      const feature = isObject(facts) ? member(facts, "feature") : undefined;
      if (isName(feature)) return { allowed: false, reason, entitlement: { feature } };
      break;
    }
    case "quota": {
      const facts = member(holder, "quota");
      if (!isObject(facts)) break;
      const name = member(facts, "name");
      const used = count(member(facts, "used"));
      const hardLimit = count(member(facts, "hardLimit"));
      if (isName(name) && used !== undefined && hardLimit !== undefined) {
        return { allowed: false, reason, quota: { name, used, hardLimit } };
      }
      break;
    }
  }
  return { allowed: false };
}

/**
 * Reads an AuthZEN decision. It is allowed only if `decision` is `true`, has no answer if
 * it is malformed or carries an error, and is otherwise refused: for one of the five
 * reasons if its facts are well formed, and plainly if not.
 */
export function readDecision(value: unknown): Decision | undefined {
  if (!isObject(value)) return undefined;
  const decision = member(value, "decision");
  if (decision === true) return { allowed: true };
  if (decision !== false) return undefined;
  const context = member(value, "context");
  if (!isObject(context)) return { allowed: false };
  if (isObject(member(context, "error"))) return undefined;
  return refusal(member(context, "reason"), context);
}

/**
 * Reads an AuthZEN Evaluations response to so many checks, in the order they were asked.
 * A response that does not answer exactly that many has no answer for any of them.
 */
export function readEvaluations(response: unknown, checks: number): (Decision | undefined)[] {
  const items = isObject(response) ? member(response, "evaluations") : undefined;
  if (!Array.isArray(items) || items.length !== checks) {
    return Array.from({ length: checks }, () => undefined);
  }
  return items.map((item) => readDecision(item));
}

/**
 * Reads the body of a refused request. It is a refusal if it is a mayi problem, plain
 * when its reason or facts are not ones this reader knows, and `undefined` if the problem
 * is not mayi's and so is the caller's to handle. The status and title are not consulted.
 */
export function readProblem(body: unknown): Refused | undefined {
  if (!isObject(body)) return undefined;
  const type = member(body, "type");
  if (typeof type !== "string" || !type.startsWith(problems)) return undefined;
  return refusal(type.slice(problems.length), body);
}
