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
