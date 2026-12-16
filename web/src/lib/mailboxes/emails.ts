// One-to-one email from one's own mailbox (decision 0086): what the form
// sends, the limits the API keeps, and whether the writer can send now.

/** An activity's summary, which holds the subject once sent. */
export const MAX_EMAIL_SUBJECT = 200;
/** An activity's details, which hold the text once sent. */
export const MAX_EMAIL_TEXT = 10000;

export type EmailValues = { to: string; subject: string; text: string; caseId?: string };

/** Whether the writer may email from their own mailbox here, and if not why. */
export type MailboxReadiness = "working" | "needs_reconnect" | "none" | "unavailable";

/** The readiness the GET /mailbox answer gives. */
export function readiness(state: { available: boolean; mailbox?: { status: "working" | "needs_reconnect" } | null } | null): MailboxReadiness {
  if (!state || !state.available) return "unavailable";
  if (!state.mailbox) return "none";
  return state.mailbox.status;
}

/** Whether a subject is one line within the limit, as the API checks. */
export function validSubject(subject: string): boolean {
  const s = subject.trim();
  return s.length > 0 && [...s].length <= MAX_EMAIL_SUBJECT && !/[\u0000-\u001f\u007f]/.test(s);
}
