// Checked by the compiler and never run: what the components let a page ask.
import { createClient, type Decision } from "@shutthegoatup/mayi";
import type { ReactNode } from "react";

import { catalogue } from "../../mayi/test/catalogue.gen.ts";
import { type CheckQuery, createMayI, type MayIProps, type RefusedFor } from "../src/index.ts";

const client = createClient({ catalogue, url: "/access/v1/evaluations", subject: () => undefined });
const { MayI, MayIProvider, useMayI, queries } = createMayI(client, "studio");

const studio = { type: "studio", id: "st_9" } as const;
const project = { type: "project", id: "p_7" } as const;

const refusal = (d: RefusedFor<"entitlement">): ReactNode => d.entitlement.feature;

declare const loading: typeof project | undefined;

export const page: ReactNode = (
  <MayIProvider resource={studio}>
    <MayI do="members.invite">invite</MayI>
    <MayI do="plan.change" on={{ type: "studio", id: "st_8" }} permission="ask an owner" />
    <MayI do="project.update" on={project} />
    <MayI do="project.update" on={loading} />
    <MayI do="members.invite" quota={(d) => `${d.quota.used} of ${d.quota.hardLimit}`} standing={null} />
    <MayI do="custom_domain.set" entitlement={refusal} />
  </MayIProvider>
);

// An app that shows the same for a reason everywhere wraps MayI once, for any action.
export function Gate<A extends keyof typeof catalogue & string>(
  props: MayIProps<typeof catalogue, "studio", A>,
): ReactNode {
  return <MayI quota="full" {...props} />;
}
export const gated: ReactNode = (
  <>
    <Gate do="members.invite">invite</Gate>
    <Gate do="project.update" on={project} quota={(d) => d.quota.used} />
  </>
);
// @ts-expect-error the wrapper still asks which project
export const gatedUnnamed: ReactNode = <Gate do="project.update" />;

// @ts-expect-error a misspelt action
export const misspelt: ReactNode = <MayI do="members.invit" />;
// @ts-expect-error a project is not the provider's kind of resource, so it is named
export const unnamed: ReactNode = <MayI do="project.update" />;
// @ts-expect-error members are invited to a studio, not a project
export const wrongKind: ReactNode = <MayI do="members.invite" on={project} />;
// @ts-expect-error a refusal for the person carries no quota
export const wrongFacts: ReactNode = <MayI do="members.invite" permission={(d) => d.quota.used} />;
// @ts-expect-error there are five reasons, and no sixth to show something for
export const sixth: ReactNode = <MayI do="members.invite" region="elsewhere" />;

// @ts-expect-error what one reason shows is not given another's refusal
export const crossed: ReactNode = <MayI do="members.invite" quota={refusal} />;

// @ts-expect-error the provider's resource is a studio
export const wrongProvider: ReactNode = <MayIProvider resource={project} />;

export const showing: unknown = createMayI(client, "studio", { noAnswer: "show" });
// @ts-expect-error what has no answer is shown or hidden, nothing else
export const neither: unknown = createMayI(client, "studio", { noAnswer: "disable" });

export function hooks(name: string): (Decision | undefined)[] {
  return [
    useMayI("plan.change"),
    useMayI("plan.change", studio),
    useMayI("project.update", project),
    useMayI("project.update", loading),
    // @ts-expect-error a misspelt action
    useMayI("plan.chnage", studio),
    // @ts-expect-error an action is a name from the catalogue, not any string
    useMayI(name, studio),
    // @ts-expect-error a project is not the provider's kind of resource, so it is named
    useMayI("project.update"),
    // @ts-expect-error a plan is changed for a studio, not a project
    useMayI("plan.change", project),
  ];
}

export const one: CheckQuery = queries.check("project.read", project);
export const prefix: readonly ["mayi"] = queries.all;
// @ts-expect-error a misspelt action
export const noSuch: CheckQuery = queries.check("project.raed", project);
// @ts-expect-error a project is read, not a studio
export const wrongQuery: CheckQuery = queries.check("project.read", studio);

// @ts-expect-error the catalogue does nothing to an invoice
export const noSuchKind: unknown = createMayI(client, "invoice");
