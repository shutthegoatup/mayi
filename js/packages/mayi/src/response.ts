import { type AnyRefusal, type Own, readProblem, type Refused, type StandardRefusal } from "./read.ts";

/** The part of a fetch `Response` that {@link refusalIn} reads. */
export interface ProblemResponse {
  readonly headers: { get(name: string): string | null };
  clone(): { json(): Promise<unknown> };
}

/**
 * Reads the refusal in an API response, if it is a mayi problem or one of `own`. It gives `undefined` for
 * any other response, which is the caller's to handle, and leaves the body unread for it.
 *
 * A refusal the page did not expect means the answers it holds are out of date.
 */
export async function refusalIn<R extends AnyRefusal = StandardRefusal>(
  response: ProblemResponse,
  ...own: Own<R>
): Promise<Refused<R> | undefined> {
  const type = response.headers.get("Content-Type")?.split(";")[0]?.trim().toLowerCase();
  if (type !== "application/problem+json") return undefined;
  try {
    return readProblem<R>(await response.clone().json(), ...own);
  } catch {
    return undefined;
  }
}
