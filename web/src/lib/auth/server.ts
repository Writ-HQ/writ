import "server-only";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";

import type { Locale } from "../../i18n/routing";
import { nextStep, type ApiProblem } from "../api/call";
import { readAuthConfig } from "./config";
import { nowSeconds } from "./oidc";
import { problemPath, signInPath } from "./paths";
import { appHome } from "./return-to";
import { cookieNames, openSession, type Session } from "./session";

// The session in server components, server actions and route handlers.
// proxy.ts has already refreshed it for this request if it was due, so
// this only reads; it cannot write cookies from a server component anyway.

/** The signed-in user's session, or null. */
export async function getSession(): Promise<Session | null> {
  // Cookies first, settings second: reading cookies is what makes the
  // page render per request. Checking settings first would let a build
  // without them prerender a page that never reads the session.
  const jar = await cookies();
  const result = readAuthConfig();
  if (!result.ok) return null;
  return openSession(jar.get(cookieNames(result.config).session.name)?.value, result.config, nowSeconds());
}

/**
 * The session, or a redirect to sign in. Every page and server action under
 * /app calls this itself rather than relying on proxy.ts alone.
 */
export async function requireSession(locale: Locale, returnTo = appHome(locale)): Promise<Session> {
  const session = await getSession();
  if (!session) redirect(signInPath({ locale, returnTo }));
  return session;
}

/** Sends the user wherever an API problem calls for. */
export function redirectForProblem(problem: ApiProblem, session: Session, locale: Locale, returnTo = appHome(locale)): never {
  const step = nextStep(problem, session.signedInAt, nowSeconds());
  if (step.kind === "sign-in") redirect(signInPath({ locale, returnTo, prompt: step.prompt }));
  redirect(problemPath(locale, step.problem));
}
