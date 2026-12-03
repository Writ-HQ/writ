import createMiddleware from "next-intl/middleware";
import type { NextRequest } from "next/server";

import { routing } from "../i18n/routing";
import { protectApp, type ProtectDeps } from "./auth/protect";

const handleI18nRouting = createMiddleware(routing);

/**
 * What src/proxy.ts runs before every page, with its dependencies passed
 * in so that tests can supply them. Two jobs:
 *   1. /[locale]/app needs sign-in, and its access token is refreshed
 *      here (src/lib/auth/protect.ts).
 *   2. Requests without a locale prefix get one (next-intl).
 */
export function createProxy(deps: ProtectDeps) {
  return async function proxy(request: NextRequest) {
    const auth = await protectApp(request, deps);
    if (auth.kind === "redirect") return auth.response;

    // next-intl forwards the request's headers, so a session refreshed
    // above (set on request.cookies) reaches the page rendered for this
    // request.
    const response = handleI18nRouting(request);
    auth.apply(response);
    return response;
  };
}
