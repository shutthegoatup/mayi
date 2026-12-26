import {
  type Catalogue,
  type Client,
  type Decision,
  NoAnswer,
  type Reason,
  type Refused,
  type Resource,
  type Subject,
} from "@shutthegoatup/mayi";
import { useQuery } from "@tanstack/react-query";
import { type ComponentType, createContext, createElement, type ReactNode, useContext } from "react";

/** A refusal for one reason, with that reason's facts. */
export type RefusedFor<R extends Reason> = Extract<Refused, { readonly reason: R }>;

/** What a page shows for each reason: a component given the refusal, or `null` for nothing. */
export type RefusedWith = {
  readonly [R in Reason]: ComponentType<{ readonly decision: RefusedFor<R> }> | null;
};

/** What one check shows for a reason: something to render, or a function of the refusal. */
export type Shown<R extends Reason> = ReactNode | ((decision: RefusedFor<R>) => ReactNode);

export interface MayIProviderProps<Default extends string> {
  /** What a check is about when it names no resource. */
  readonly resource: Resource<Default>;
  /** What to show for a refusal, by its reason. A refusal with no reason shows nothing. */
  readonly refused: RefusedWith;
  /** Whether what has no answer is shown or hidden. Default: hidden. */
  readonly noAnswer?: "show" | "hide";
  readonly children?: ReactNode;
}

export type MayIProps<C extends Catalogue, Default extends string, A extends keyof C & string> = {
  readonly do: A;
  /** Shown when the answer is yes. */
  readonly children?: ReactNode;
} & { readonly [R in Reason]?: Shown<R> } & (C[A] extends Default
    ? { readonly on?: Resource<C[A]> | undefined }
    : { readonly on: Resource<C[A]> | undefined });

/** A check as TanStack Query options: what the hook reads, and what a loader can ask ahead. */
export interface CheckQuery {
  readonly queryKey: readonly [
    "mayi",
    subjectType: string | null,
    subjectId: string | null,
    action: string,
    resourceType: string,
    resourceId: string,
  ];
  readonly queryFn: () => Promise<Decision>;
}

export interface Bindings<C extends Catalogue, Default extends string> {
  MayIProvider(props: MayIProviderProps<Default>): ReactNode;
  /**
   * Shows its children if the signed-in person may do the action. A refusal shows what the
   * check or the provider gives for its reason, and never the children.
   */
  MayI<A extends keyof C & string>(props: MayIProps<C, Default, A>): ReactNode;
  /**
   * The answer to a check, or `undefined` while there is none: neither yes nor no. A
   * resource given as `undefined` is one not known yet, which has no answer.
   */
  useMayI<A extends keyof C & string>(
    action: A,
    ...on: C[A] extends Default ? [resource?: Resource<C[A]> | undefined] : [resource: Resource<C[A]> | undefined]
  ): Decision | undefined;
  readonly queries: {
    /** The key every answer is cached under: invalidate it when the answers may have changed. */
    readonly all: readonly ["mayi"];
    check<A extends keyof C & string>(action: A, resource: Resource<C[A]>): CheckQuery;
  };
}

/** No answer, because the check was asked for someone who is no longer signed in. */
class PersonChanged extends NoAnswer {}

interface Provided {
  readonly resource: Resource;
  readonly refused: RefusedWith;
  readonly noAnswer: "show" | "hide";
}

function shown<R extends Reason>(
  given: Shown<R> | undefined,
  Component: RefusedWith[R],
  decision: RefusedFor<R>,
): ReactNode {
  if (given !== undefined) return typeof given === "function" ? given(decision) : given;
  return Component ? createElement(Component, { decision }) : null;
}

/**
 * Makes the components and the hook that ask `client`, typed by its catalogue. A check may
 * leave out its resource if the action is done to a `defaultType`: it is then about the
 * provider's.
 */
export function createMayI<const C extends Catalogue, const Default extends C[keyof C] & string>(
  client: Client<C>,
  defaultType: Default,
): Bindings<C, Default> {
  const Context = createContext<Provided | undefined>(undefined);

  // The signatures above hold the catalogue's types. In here a check is any name on any
  // resource, and the client rejects what its catalogue does not hold.
  const untyped: Client<Catalogue> = client;

  function query(action: string, resource: Resource): CheckQuery {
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

  function useCheck(action: string, resource: Resource | undefined): Decision | undefined {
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
    const value = { resource: props.resource, refused: props.refused, noAnswer: props.noAnswer ?? "hide" };
    return createElement(Context, { value }, props.children);
  }

  function MayI(
    props: { readonly do: string; readonly on?: Resource | undefined; readonly children?: ReactNode } & {
      readonly [R in Reason]?: Shown<R>;
    },
  ): ReactNode {
    const provided = useContext(Context);
    if (!provided) throw new Error("mayi: <MayI> needs a <MayIProvider> above it");
    const decision = useCheck(props.do, "on" in props ? props.on : provided.resource);
    if (!decision) return provided.noAnswer === "show" ? props.children : null;
    if (decision.allowed) return props.children;
    switch (decision.reason) {
      case "rbac":
        return shown(props.rbac, provided.refused.rbac, decision);
      case "standing":
        return shown(props.standing, provided.refused.standing, decision);
      case "entitlement":
        return shown(props.entitlement, provided.refused.entitlement, decision);
      case "quota":
        return shown(props.quota, provided.refused.quota, decision);
      default:
        return null;
    }
  }

  function useMayI(action: string, ...on: [resource?: Resource | undefined]): Decision | undefined {
    const provided = useContext(Context);
    if (on.length === 0 && !provided) {
      throw new Error(`mayi: ${action} names no resource and has no <MayIProvider> above it`);
    }
    return useCheck(action, on.length === 0 ? provided?.resource : on[0]);
  }

  return { MayIProvider, MayI, useMayI, queries: { all: ["mayi"], check: query } };
}
