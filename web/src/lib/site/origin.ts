// The site's own origin for redirects a route handler builds. Behind the
// load balancer (decision 0081), a route handler's request carries the
// address the server listens on (http://0.0.0.0:3000), not the site's, so
// APP_URL comes first. Locally, without APP_URL, the request's own origin.
export function siteOrigin(requestUrl: string, appUrl: string | undefined = process.env.APP_URL): string {
  const configured = appUrl?.trim();
  if (configured) {
    try {
      return new URL(configured).origin;
    } catch {
      // Not a URL: the request's origin, as without it.
    }
  }
  return new URL(requestUrl).origin;
}

/**
 * APP_URL's origin, for pages that tell someone the site's address (such
 * as the checkout address Helcim must allow); null without a usable one.
 */
export function configuredOrigin(appUrl: string | undefined = process.env.APP_URL): string | null {
  const configured = appUrl?.trim();
  if (!configured) return null;
  try {
    return new URL(configured).origin;
  } catch {
    return null;
  }
}
