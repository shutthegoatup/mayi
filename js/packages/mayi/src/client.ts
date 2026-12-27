import {
  type AnyRefusal,
  type Decision,
  type OwnReasons,
  type Reason,
  readEvaluations,
  type StandardRefusal,
} from "./read.ts";

/** Each action an app declares, and the type of resource it is done to. */
export type Catalogue = Readonly<Record<string, string>>;

/** Who is asking. */
export interface Subject {
  readonly type: string;
  readonly id: string;
}

/** What an action is done to. */
export interface Resource<Type extends string = string> {
  readonly type: Type;
  readonly id: string;
}

/**
 * The part of `fetch` a client uses, which the platform's own `fetch` fits. An app passes
 * the one that carries its session.
 */
export type Fetch = (
  url: string,
  init: { method: "POST"; headers: Record<string, string>; body: string },
) => Promise<{ readonly status: number; json(): Promise<unknown> }>;

export type ClientOptions<C extends Catalogue, R extends AnyRefusal = StandardRefusal> = {
  /** The app's actions, as its Go catalogue writes them for TypeScript. */
  readonly catalogue: C;
  /** The Access Evaluations endpoint of the app's own server. */
  readonly url: string;
  /**
   * The signed-in person, named exactly as the server's session names them: the server
   * refuses a request about anyone else. `undefined` while nobody is signed in.
   */
  readonly subject: () => Subject | undefined;
  /** Sends the request. Default: the platform's `fetch`. */
  readonly fetch?: Fetch;
  /** The most checks in one request, which is the server's own limit. Default: 100. */
  readonly maxEvaluations?: number;
} & ([Exclude<R["reason"], Reason>] extends [never]
  ? { readonly reasons?: Readonly<Record<string, never>> | undefined }
  : {
      /** The app's own reasons, each with its problem's `type`. Any other is a plain refusal. */
      readonly reasons: OwnReasons<R>;
    });

// A reason is a member of a decision and a prop of a component, which have these already. The
// server refuses the names too.
const taken = new Set(
  ("permission scope standing entitlement quota allowed children context decision detail do error " +
    "instance key metadata on reason ref status title type").split(" "),
);

/**
 * A check has no answer: neither yes nor no. The server could not say, or could not be
 * reached, or nobody is signed in. `cause` is what went wrong, when something did.
 */
export class NoAnswer extends Error {
  override readonly name = "NoAnswer";
}

export interface Client<C extends Catalogue, R extends AnyRefusal = StandardRefusal> {
  readonly catalogue: C;
  /** The signed-in person, as the options' `subject` gives them now. */
  subject(): Subject | undefined;
  /**
   * Asks whether the person signed in now may do the action to the resource. Checks made
   * for them in the same turn of the event loop go to the server as one request.
   *
   * The promise rejects with {@link NoAnswer} when there is no answer, so that what is
   * neither yes nor no is never read as either. An action the catalogue does not hold,
   * a resource of another type than the action's, or one without an id is a `TypeError`.
   */
  check<A extends keyof C & string>(action: A, resource: Resource<C[A]>): Promise<Decision<R>>;
}

interface Waiting {
  readonly action: string;
  readonly resource: Resource;
  readonly waiters: { resolve(decision: Decision<AnyRefusal>): void; reject(error: unknown): void }[];
}

/** One person's checks, by what each asks. */
interface Batch {
  readonly subject: Subject;
  readonly checks: Map<string, Waiting>;
}

/**
 * Makes a client for the app's own server. An app with reasons of its own says what they are,
 * `createClient<typeof catalogue, Refusal>`, and gives `reasons`.
 */
export function createClient<const C extends Catalogue, R extends AnyRefusal = StandardRefusal>(
  options: ClientOptions<C, R>,
): Client<C, R> {
  const { catalogue, url } = options;
  const max = options.maxEvaluations ?? 100;
  if (!Number.isSafeInteger(max) || max < 1) {
    throw new TypeError("mayi: maxEvaluations is a whole number above zero");
  }
  const own: Readonly<Record<string, string>> = { ...options.reasons };
  for (const name of Object.keys(own)) {
    if (taken.has(name)) throw new TypeError(`mayi: ${name} cannot be a reason of the app's own`);
  }
  // Looked up when used, so that a fetch the app replaces later is the one called.
  const send: Fetch = options.fetch ?? ((to, init) => globalThis.fetch(to, init));

  const batches = new Map<string, Batch>();

  function settle(
    asked: readonly Waiting[],
    answers: readonly (Decision<AnyRefusal> | undefined)[],
    cause?: unknown,
  ): void {
    asked.forEach((check, i) => {
      const answer = answers[i];
      for (const waiter of check.waiters) {
        if (answer) waiter.resolve(answer);
        else waiter.reject(new NoAnswer(`mayi: no answer to ${check.action}`, { cause }));
      }
    });
  }

  async function ask(subject: Subject, asked: readonly Waiting[]): Promise<void> {
    try {
      const response = await send(url, {
        method: "POST",
        headers: { "Content-Type": "application/json", Accept: "application/json" },
        body: JSON.stringify({
          subject,
          evaluations: asked.map(({ action, resource }) => ({ action: { name: action }, resource })),
        }),
      });
      // Anything but a 200 is the request failing, which answers nothing: it is not a refusal.
      if (response.status !== 200) throw new Error(`mayi: the server answered ${response.status}`);
      settle(asked, readEvaluations<AnyRefusal>(await response.json(), asked.length, own));
    } catch (cause) {
      settle(asked, [], cause);
    }
  }

  // Each person has a batch and a request of their own: on a server, checks made in one turn
  // may be for several, and an answer for one is never given to another.
  function batchFor({ type, id }: Subject): Batch {
    const key = JSON.stringify([type, id]);
    let batch = batches.get(key);
    if (!batch) {
      batch = { subject: { type, id }, checks: new Map() };
      batches.set(key, batch);
      setTimeout(flush, 0, key, batch);
    }
    return batch;
  }

  function flush(key: string, { subject, checks }: Batch): void {
    batches.delete(key);
    const asked = [...checks.values()];
    // A request that fails takes only its own checks' answers with it.
    for (let from = 0; from < asked.length; from += max) {
      void ask(subject, asked.slice(from, from + max));
    }
  }

  return {
    catalogue,
    subject: () => options.subject(),
    check(action, resource) {
      const type = Object.hasOwn(catalogue, action) ? catalogue[action] : undefined;
      if (type === undefined) {
        return Promise.reject(new TypeError(`mayi: ${action} is not an action in the catalogue`));
      }
      if (resource.type !== type) {
        return Promise.reject(new TypeError(`mayi: ${action} is done to a ${type}, not a ${resource.type}`));
      }
      // The server rejects a whole request for one malformed check, so it is not sent.
      if (typeof resource.id !== "string" || resource.id === "") {
        return Promise.reject(new TypeError(`mayi: the ${type} that ${action} is done to has no id`));
      }
      let batch: Batch;
      try {
        const subject = options.subject();
        if (!subject) throw new Error("mayi: nobody is signed in");
        batch = batchFor(subject);
      } catch (cause) {
        return Promise.reject(new NoAnswer(`mayi: no answer to ${action}`, { cause }));
      }
      return new Promise<Decision<R>>((resolve, reject) => {
        const key = JSON.stringify([action, resource.type, resource.id]);
        let check = batch.checks.get(key);
        if (!check) {
          check = { action, resource: { type: resource.type, id: resource.id }, waiters: [] };
          batch.checks.set(key, check);
        }
        check.waiters.push({ resolve: (decision) => resolve(decision as Decision<R>), reject });
      });
    },
  };
}
