import {
  type AnyRefusal,
  type Catalogue,
  type Client,
  type Decision,
  NoAnswer,
  type Refused,
  type Resource,
  type StandardRefusal,
  type Subject,
} from "@shutthegoatup/mayi";
import { useQuery } from "@tanstack/react-query";
import { createContext, createElement, type Key, type ReactNode, useContext } from "react";

/** A refusal for one reason, with that reason's facts. */
export type RefusedFor<K extends R["reason"], R extends AnyRefusal = StandardRefusal> = Extract<
  Refused<R>,
  { readonly reason: K }
>;

/** What one check shows for a reason: something to render, or a function of the refusal. */
export type Shown<K extends R["reason"], R extends AnyRefusal = StandardRefusal> =
  | ReactNode
  | ((decision: RefusedFor<K, R>) => ReactNode);

export interface MayIProviderProps<Default extends string> {
  /** What a check is about when it names no resource. */
  readonly resource: Resource<Default>;
  readonly children?: ReactNode;
}

export interface Options {
  /** Whether `<MayI>` shows or hides its children while there is no answer. Default: hides. */
  readonly noAnswer?: "show" | "hide";
}

export type MayIProps<
  C extends Catalogue,
  Default extends string,
  A extends keyof C & string,
  R extends AnyRefusal = StandardRefusal,
> = {
  readonly do: A;
  // Without it, TypeScript refuses `<MayI {...props} />` in an app's own generic wrapper.
  readonly key?: Key | null | undefined;
  /** Shown when the answer is yes. */
  readonly children?: ReactNode;
} & { readonly [K in R["reason"]]?: Shown<K, R> } & (C[A] extends Default
    ? { readonly on?: Resource<C[A]> | undefined }
    : { readonly on: Resource<C[A]> | undefined });

/** A check as TanStack Query options: what the hook reads, and what a loader can ask ahead. */
export interface CheckQuery<R extends AnyRefusal = StandardRefusal> {
  readonly queryKey: readonly [
    "mayi",
    subjectType: string | null,
    subjectId: string | null,
    action: string,
    resourceType: string,
    resourceId: string,
  ];
  readonly queryFn: () => Promise<Decision<R>>;
}

export interface Bindings<
  C extends Catalogue,
  Default extends string,
  R extends AnyRefusal = StandardRefusal,
> {
  MayIProvider(props: MayIProviderProps<Default>): ReactNode;
  /**
   * Shows its children if the signed-in person may do the action. A refusal shows what the
   * check gives for its reason, or nothing, and never the children.
   */
  MayI<A extends keyof C & string>(props: MayIProps<C, Default, A, R>): ReactNode;
  /**
   * The answer to a check, or `undefined` while there is none: neither yes nor no. A
   * resource given as `undefined` is one not known yet, which has no answer.
   */
  useMayI<A extends keyof C & string>(
    action: A,
    ...on: C[A] extends Default ? [resource?: Resource<C[A]> | undefined] : [resource: Resource<C[A]> | undefined]
  ): Decision<R> | undefined;
  readonly queries: {
    /** The key every answer is cached under: invalidate it when the answers may have changed. */
    readonly all: readonly ["mayi"];
    check<A extends keyof C & string>(action: A, resource: Resource<C[A]>): CheckQuery<R>;
  };
}

/** No answer, because the check was asked for someone who is no longer signed in. */
class PersonChanged extends NoAnswer {}

type Untyped = Shown<string, AnyRefusal>;

function shown(given: Untyped, decision: RefusedFor<string, AnyRefusal>): ReactNode {
  if (typeof given !== "function") return given;
  return createElement(Refusal, { key: decision.reason, render: () => given(decision) });
}

// A component of its own, so that a function which uses hooks may be given for a reason.
function Refusal({ render }: { readonly render: () => ReactNode }): ReactNode {
  return render();
}

/**
 * Makes the components and the hook that ask `client`, typed by its catalogue. A check may
 * leave out its resource if the action is done to a `defaultType`: it is then about the
 * provider's.
 */
export function createMayI<
  const C extends Catalogue,
  const Default extends C[keyof C] & string,
  R extends AnyRefusal = StandardRefusal,
>(
  client: Client<C, R>,
  defaultType: Default,
  { noAnswer = "hide" }: Options = {},
): Bindings<C, Default, R> {
  const Context = createContext<{ readonly resource: Resource } | undefined>(undefined);

  // The signatures above hold the catalogue's types. In here a check is any name on any
  // resource, and the client rejects what its catalogue does not hold.
  const untyped: Client<Catalogue, AnyRefusal> = client;

  function query(action: string, resource: Resource): CheckQuery<AnyRefusal> {
    const subject = untyped.subject();
    return {
      queryKey: ["mayi", subject?.type ?? null, subject?.id ?? null, action, resource.type, resource.id],
      // The client asks as whoever is signed in when it is called. An answer is kept under
      // this person's key only if it was them before the request, and still is after.
      queryFn: async () => {
        stillSignedIn(subject, action);
        const decision = await untyped.check(action, resource);
        stillSignedIn(subject, action);
        return decision;
      },
    };
  }

  function stillSignedIn(subject: Subject | undefined, action: string): void {
    const now = untyped.subject();
    if (now?.type !== subject?.type || now?.id !== subject?.id) {
      throw new PersonChanged(`mayi: no answer to ${action}: the signed-in person changed`);
    }
  }

  function useCheck(action: string, resource: Resource | undefined): Decision<AnyRefusal> | undefined {
    return useQuery({
      ...query(action, resource ?? { type: "", id: "" }),
      enabled: resource !== undefined && untyped.subject() !== undefined,
      // An app may have every query show the last one's data until its own comes. Here that
      // would be the answer to another check, or for another person.
      placeholderData: () => undefined,
      // No answer may pass, so it is asked again as often as TanStack Query retries by
      // default. A check the page wrote wrongly fails at once. So does one asked for
      // someone who has signed out: its error is what renders the check again, to ask
      // for whoever is signed in now.
      retry: (failures, error) =>
        error instanceof NoAnswer && !(error instanceof PersonChanged) && failures < 3,
      throwOnError: (error) => !(error instanceof NoAnswer),
    }).data;
  }

  function MayIProvider(props: MayIProviderProps<Default>): ReactNode {
    if (props.resource.type !== defaultType) {
      throw new TypeError(`mayi: the provider's resource is a ${defaultType}, not a ${props.resource.type}`);
    }
    // A new value each time, so that every check below renders again with the provider
    // and reads who is signed in afresh, however the page between them is memoized.
    return createElement(Context, { value: { resource: props.resource } }, props.children);
  }

  function MayI(props: {
    readonly do: string;
    readonly on?: Resource | undefined;
    readonly children?: ReactNode;
  }): ReactNode {
    const decision = useMayI(props.do, ...("on" in props ? ([props.on] as const) : ([] as const)));
    if (!decision) return noAnswer === "show" ? props.children : null;
    if (decision.allowed) return props.children;
    if (decision.reason === undefined) return null;
    return shown((props as Readonly<Record<string, Untyped>>)[decision.reason], decision);
  }

  function useMayI(action: string, ...on: [resource?: Resource | undefined]): Decision<AnyRefusal> | undefined {
    const provided = useContext(Context);
    if (on.length === 0 && !provided) {
      throw new Error(`mayi: ${action} names no resource and has no <MayIProvider> above it`);
    }
    return useCheck(action, on.length === 0 ? provided?.resource : on[0]);
  }

  // The client reads no refusal but those of R.
  return { MayIProvider, MayI, useMayI, queries: { all: ["mayi"], check: query } } as Bindings<C, Default, R>;
}
