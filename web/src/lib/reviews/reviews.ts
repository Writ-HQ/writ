// Reviewing a trial's large first mailing (decision 0067): what a platform
// admin's decision carries, checked before it goes to the API, which
// checks it again.

import { z } from "zod";

/** The longest note a refusal may carry (the API's MaxReviewNote). */
export const REVIEW_NOTE_MAX = 500;

export type Decision = { tenant_id: string; mailing_id: string; note?: string };

const ids = z.object({ tenant_id: z.uuid(), mailing_id: z.uuid() });
const note = z.string().trim().max(REVIEW_NOTE_MAX);

/**
 * A decision's body, or null if its ids are not ids or the note is too
 * long. An empty note is left out: a refusal need not explain itself.
 */
export function parseDecision(tenantId: unknown, mailingId: unknown, rawNote?: unknown): Decision | null {
  const got = ids.safeParse({ tenant_id: tenantId, mailing_id: mailingId });
  if (!got.success) return null;
  if (rawNote === undefined || rawNote === null) return got.data;
  const n = note.safeParse(rawNote);
  if (!n.success) return null;
  return n.data === "" ? got.data : { ...got.data, note: n.data };
}
