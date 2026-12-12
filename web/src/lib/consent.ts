// The visitor's cookie choice (the box on the public website). Writ's site
// sets only cookies it needs to work; the one thing a visitor may refuse is
// error reports sent from their browser (Sentry, decision 0040). The choice
// lives in a cookie of its own for 180 days, then the box asks again.

export const CONSENT_COOKIE = "writ-cookie-choice";
export const CONSENT_DAYS = 180;
/** Fired on window when the visitor chooses, so error reporting can start. */
export const CONSENT_EVENT = "writ-cookie-choice";

export type Consent = "all" | "necessary";

/** The choice in a Cookie header or document.cookie, or null if none. */
export function readConsent(cookies: string): Consent | null {
  for (const part of cookies.split(";")) {
    const [name, ...rest] = part.trim().split("=");
    if (name !== CONSENT_COOKIE) continue;
    const value = rest.join("=");
    return value === "all" || value === "necessary" ? value : null;
  }
  return null;
}

/** The Set-Cookie value (for document.cookie) that records a choice. */
export function consentCookie(choice: Consent, secure: boolean): string {
  const attrs = [`${CONSENT_COOKIE}=${choice}`, "Path=/", `Max-Age=${CONSENT_DAYS * 24 * 60 * 60}`, "SameSite=Lax"];
  if (secure) attrs.push("Secure");
  return attrs.join("; ");
}

/**
 * Pages the box stays off: the signed-in app (error reports are part of the
 * service there, under the terms), the overview preview the home page
 * frames, and embed pages framed by other organisations' websites.
 */
export function consentBoxHidden(pathname: string): boolean {
  const rest = pathname.replace(/^\/(en|fr)(?=\/|$)/, "");
  return /^\/(app|preview)(\/|$)/.test(rest) || /\/embed\/?$/.test(rest);
}

/** Whether browser error reports may be sent on this page. */
export function errorReportsAllowed(pathname: string, cookies: string): boolean {
  const rest = pathname.replace(/^\/(en|fr)(?=\/|$)/, "");
  if (/^\/app(\/|$)/.test(rest)) return true;
  return readConsent(cookies) === "all";
}
