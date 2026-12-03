import { authPagesEnabled } from "../flags";
import { readAuthConfig } from "./config";
import { discover, nowSeconds } from "./oidc";
import type { RouteDeps } from "./routes";

/** The real dependencies of the sign-in routes, read on each request. */
export function routeDeps(): RouteDeps {
  return { config: readAuthConfig(), discover, now: nowSeconds, authPagesEnabled };
}
