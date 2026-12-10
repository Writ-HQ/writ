// Switches for parts of the site that are built but not ready to show.

/**
 * The log-in and sign-up pages, and the header's "Log in" link, are hidden
 * while Writ takes waitlist signups. Hidden, the pages answer 404 and
 * nothing links to them, and a sign-in started elsewhere cannot open
 * Zitadel's registration form. AUTH_PAGES_ENABLED=true shows them.
 *
 * Read at build time, not at request time: next.config.ts writes the
 * value into the build, so that the prerendered pages, the landing page's
 * header and the sign-in routes always agree. Changing it takes a new
 * build. On Vercel that means redeploying, which a change of environment
 * variable needs anyway: Vercel applies it only to new deployments.
 *
 * Signing in to /app works whatever this says. Whether anyone may create
 * an account is Zitadel's "Register allowed" setting
 * (docs/runbooks/zitadel-web-app.md).
 */
export const authPagesEnabled = process.env.AUTH_PAGES_ENABLED === "true";

/**
 * Whether anyone may start a free trial: the landing page's "Join the
 * waitlist" buttons become "Start free trial" and go to /signup (decision
 * 0067). Needs the auth pages, as /signup is one of them, and on the API
 * TENANT_SELF_SERVE and TENANT_TRIALS, and Zitadel's "Register allowed"
 * (docs/runbooks/zitadel-web-app.md). Read at build time, like
 * AUTH_PAGES_ENABLED.
 */
export const signupOpen = authPagesEnabled && process.env.SIGNUP_OPEN === "true";

/**
 * Where to report abuse of Writ (spam sent through it, a workspace
 * impersonating someone), or null for nowhere yet: the contact page, the
 * legal pages and the footer show it only when set (decision 0067).
 * ABUSE_EMAIL, read at build time like the flags above.
 */
export const abuseEmail = parseAbuseEmail(process.env.ABUSE_EMAIL);

/** An address as ABUSE_EMAIL gives it, or null if it is empty or not one. */
export function parseAbuseEmail(value: string | undefined): string | null {
  const v = value?.trim() ?? "";
  return /^[^\s@<>"]+@[^\s@<>"]+\.[a-z]{2,}$/i.test(v) ? v : null;
}
