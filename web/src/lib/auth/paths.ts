import type { Locale } from "../../i18n/routing";

// Where the sign-in routes and pages live. The routes are under /api,
// outside the locale tree, and take the locale as a parameter; the pages
// that explain a problem are under each locale.

export const LOGIN_ROUTE = "/api/auth/login";
export const CALLBACK_ROUTE = "/api/auth/callback";
export const LOGOUT_ROUTE = "/api/auth/logout";

/** Pages for a forgotten password, under each locale (decision 0069, phase 3). */
export const FORGOT_PASSWORD_PAGE = "/forgot-password";
export const RESET_PASSWORD_PAGE = "/reset-password";

/**
 * Why a visitor was not let in, or could not continue. Each has a page at
 * /[locale]/sign-in/[reason] that says so in their language.
 */
export const signInProblems = [
  /** They cancelled at the sign-in page. */
  "cancelled",
  /** The sign-in could not be completed (expired, tampered with, or refused). */
  "failed",
  /** This deployment is missing sign-in settings. */
  "not-set-up",
  /** The sign-in service or the API cannot be reached. Nobody is signed out for it. */
  "unavailable",
  /** The account is disabled in Writ (API code account_disabled). */
  "disabled",
  /**
   * The API refused a token straight after sign-in, so signing in again
   * would loop; or the sign-in showed no second factor (decision 0069).
   */
  "rejected",
] as const;

export type SignInProblem = (typeof signInProblems)[number];

export function isSignInProblem(value: string): value is SignInProblem {
  return (signInProblems as readonly string[]).includes(value);
}

export function problemPath(locale: Locale, problem: SignInProblem): string {
  return `/${locale}/sign-in/${problem}`;
}

/** Writ's own log-in, for Zitadel's auth request. */
export function logInPath(locale: Locale, authRequest: string, providerFailed = false): string {
  return `/${locale}/login?${new URLSearchParams({ authRequest, ...(providerFailed ? { providerFailed: "" } : {}) })}`;
}

/** Writ's own sign-up (decision 0069, phase 4), for Zitadel's auth request. */
export function signUpPath(locale: Locale, authRequest: string, open: boolean): string {
  return `/${locale}/signup?${new URLSearchParams({ authRequest, ...(open ? {} : { closed: "" }) })}`;
}

export type SignInOptions = {
  locale: Locale;
  /** A path under the locale; checked again by the route. */
  returnTo?: string;
  /** "signup" asks to create an account. */
  screen?: "signup";
  /** "login" makes Zitadel ask for the user's credentials again. */
  prompt?: "login";
};

/** The link that starts a sign-in. */
export function signInPath({ locale, returnTo, screen, prompt }: SignInOptions): string {
  const params = new URLSearchParams({ locale });
  if (returnTo) params.set("returnTo", returnTo);
  if (screen) params.set("screen", screen);
  if (prompt) params.set("prompt", prompt);
  return `${LOGIN_ROUTE}?${params}`;
}
