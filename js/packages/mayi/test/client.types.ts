// Checked by the compiler and never run: what a client lets an app ask.
import { type Client, createClient, type Decision, type Resource } from "../src/index.ts";
import { catalogue } from "./catalogue.gen.ts";

const mayi = createClient({ catalogue, url: "/access/v1/evaluations", subject: () => undefined });

export const asked: Promise<Decision> = mayi.check("members.invite", { type: "studio", id: "st_9" });
export const onAProject: Promise<Decision> = mayi.check("project.update", { type: "project", id: "p_7" });

export function mistakes(name: string, studio: Resource<"studio">, anything: Resource): unknown[] {
  return [
    mayi.check("plan.change", studio),
    // @ts-expect-error a misspelt action
    mayi.check("members.invit", { type: "studio", id: "st_9" }),
    // @ts-expect-error an action is a name from the catalogue, not any string
    mayi.check(name, { type: "studio", id: "st_9" }),
    // @ts-expect-error members are invited to a studio, not a project
    mayi.check("members.invite", { type: "project", id: "p_7" }),
    // @ts-expect-error a resource has an id
    mayi.check("members.invite", { type: "studio" }),
    // @ts-expect-error a resource of some type or other may be the wrong one
    mayi.check("plan.change", anything),
  ];
}

// A catalogue written in place keeps its names too.
const small = createClient({
  catalogue: { "report.read": "report" },
  url: "/access/v1/evaluations",
  subject: () => ({ type: "user", id: "u_42" }),
});
export const inPlace: Promise<Decision> = small.check("report.read", { type: "report", id: "r_1" });

export function anotherApps(): unknown {
  // @ts-expect-error not in that catalogue
  return small.check("members.invite", { type: "studio", id: "st_9" });
}

export const typed: Client<typeof catalogue> = mayi;
// @ts-expect-error one app's client is not another's
export const mixedUp: Client<typeof catalogue> = small;

export async function guard(): Promise<string> {
  const d = await mayi.check("plan.change", { type: "studio", id: "st_9" });
  // A decision from a client is a yes or a no: no answer was thrown.
  return d.allowed ? "allowed" : (d.reason ?? "refused");
}

type Refusal = { reason: "permission" } | { reason: "mfa" };
const options = { catalogue, url: "/access/v1/evaluations", subject: () => undefined };
export const withOwn: Client<typeof catalogue, Refusal> = createClient<typeof catalogue, Refusal>({
  ...options,
  reasons: { mfa: "urn:app:mfa" },
});
// @ts-expect-error a client of an app with reasons of its own is told what they are
export const untold: unknown = createClient<typeof catalogue, Refusal>(options);
// @ts-expect-error and a client of one without is not
export const invented: unknown = createClient({ ...options, reasons: { mfa: "urn:app:mfa" } });
