// Settings for the public site, read at build time.

/**
 * Where to report abuse of Writ (spam sent through it, a workspace
 * impersonating someone), or null for nowhere yet: the contact page, the
 * legal pages and the footer show it only when set (decision 0067).
 * ABUSE_EMAIL, read at build time: next.config.ts writes it into
 * the build, and changing it takes a new one.
 */
export const abuseEmail = parseAbuseEmail(process.env.ABUSE_EMAIL);

/** An address as ABUSE_EMAIL gives it, or null if it is empty or not one. */
export function parseAbuseEmail(value: string | undefined): string | null {
  const v = value?.trim() ?? "";
  return /^[^\s@<>"]+@[^\s@<>"]+\.[a-z]{2,}$/i.test(v) ? v : null;
}
