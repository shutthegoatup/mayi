import { readProblem, type Refused } from "./read.ts";

/** The part of a fetch `Response` that {@link refusalIn} reads. */
export interface ProblemResponse {
  readonly headers: { get(name: string): string | null };
  clone(): { json(): Promise<unknown> };
}

/**
 * Reads the refusal in an API response, if it is a mayi problem. It gives `undefined` for
 * any other response, which is the caller's to handle, and leaves the body unread for it.
 *
 * A refusal the page did not expect means the answers it holds are out of date.
 */
export async function refusalIn(response: ProblemResponse): Promise<Refused | undefined> {
  const type = response.headers.get("Content-Type")?.split(";")[0]?.trim().toLowerCase();
  if (type !== "application/problem+json") return undefined;
  try {
    return readProblem(await response.clone().json());
  } catch {
    return undefined;
  }
}
