import type { components } from "../api/schema.gen";

export type Export = components["schemas"]["Export"];

/** A file name the API gave, kept to safe characters; a plain one otherwise. */
export function fileName(disposition: string | null): string {
  const m = disposition ? /filename="([A-Za-z0-9][A-Za-z0-9._-]{0,99})"\s*(?:;|$)/.exec(disposition) : null;
  return m?.[1] ?? "writ-people.csv";
}

/** Whether the page should look again soon: a file is being written. */
export function anyPreparing(exports: readonly Pick<Export, "status">[]): boolean {
  return exports.some((e) => e.status === "preparing");
}
