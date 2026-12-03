import { NextResponse, type NextRequest } from "next/server";

import type { AuthConfig, AuthConfigResult } from "./config";
import { ensureFresh, type Refresher } from "./refresh";
import { problemPath, signInPath } from "./paths";
import { isAppPath, localeOfPath } from "./return-to";
import { cookieNames, CookieTooLargeError, openSession, sealSession, sessionExpiresAt } from "./session";

// Sign-in for /[locale]/app and everything below it, run by proxy.ts before
// any page or server action there. A signed-out visitor is sent to sign in
// and comes back to the same page. A signed-in one has their access token
// refreshed here when it is about to expire, because this is the one place
// that can hand the new token to the page being rendered and also store
// it in the cookie.
//
// Pages check the session again (src/lib/auth/server.ts): Next.js advises
// against relying on proxy alone.

export type ProtectDeps = {
  config: () => AuthConfigResult;
  refresher: (config: AuthConfig) => Refresher;
  now: () => number;
};

export type Protection =
  /** Stop here and send this instead. */
  | { kind: "redirect"; response: NextResponse }
  /** Carry on; then call `apply` on whatever response is sent. */
  | { kind: "continue"; apply: (response: NextResponse) => void };

const nothing: Protection = { kind: "continue", apply: () => {} };

export async function protectApp(request: NextRequest, deps: ProtectDeps): Promise<Protection> {
  const { pathname } = request.nextUrl;
  if (!isAppPath(pathname)) return nothing;
  const locale = localeOfPath(pathname)!;

  const result = deps.config();
  if (!result.ok) {
    console.error("app: sign-in is not set up", { problems: result.problems });
    return redirect(request, problemPath(locale, "not-set-up"));
  }
  const config = result.config;
  const { session: cookie } = cookieNames(config);

  // Where to come back to. _rsc is Next.js's own cache-busting parameter.
  const back = request.nextUrl.clone();
  back.searchParams.delete("_rsc");
  const signIn = signInPath({ locale, returnTo: back.pathname + back.search });

  const now = deps.now();
  const value = request.cookies.get(cookie.name)?.value;
  const session = await openSession(value, config, now);
  if (!session) return redirect(request, signIn, value ? cookie : undefined);

  const fresh = await ensureFresh(session, now, deps.refresher(config));
  switch (fresh.status) {
    case "current":
    case "kept":
      return nothing;
    case "ended":
      return redirect(request, signIn, cookie);
    case "unavailable":
      return redirect(request, problemPath(locale, "unavailable"));
    case "refreshed": {
      let sealed: string;
      try {
        sealed = await sealSession(fresh.session, config, now);
      } catch (error) {
        if (!(error instanceof CookieTooLargeError)) throw error;
        // Keep going on the old token; it still works for a few minutes.
        console.error("app: refreshed tokens too large for the session cookie", error.message);
        return nothing;
      }
      // For the page rendered now, which reads cookies from the request...
      request.cookies.set(cookie.name, sealed);
      // ...and for the browser, for the requests after it.
      return {
        kind: "continue",
        apply: (response) => response.cookies.set(cookie.name, sealed, { ...cookie.options, maxAge: sessionExpiresAt(fresh.session) - now }),
      };
    }
  }
}

function redirect(request: NextRequest, path: string, clear?: { name: string; options: Record<string, unknown> }): Protection {
  const response = NextResponse.redirect(new URL(path, request.nextUrl.origin));
  response.headers.set("Cache-Control", "no-store");
  if (clear) response.cookies.set(clear.name, "", { ...clear.options, maxAge: 0 });
  return { kind: "redirect", response };
}
