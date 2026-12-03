import { readAuthConfig } from "./lib/auth/config";
import { nowSeconds, refresher } from "./lib/auth/oidc";
import { createProxy } from "./lib/proxy-handler";

// Runs before every page: sign-in for /[locale]/app, then the locale
// prefix (src/lib/proxy-handler.ts). Next.js 16 calls this file proxy.ts;
// it was middleware.ts before. It runs on the Node.js runtime.
export default createProxy({ config: readAuthConfig, refresher: (config) => refresher(config), now: nowSeconds });

export const config = {
  // Everything except the sign-in routes and other route handlers (/api),
  // Next.js internals and files with an extension, such as favicon.ico.
  matcher: "/((?!api|_next|_vercel|.*\\..*).*)",
};
