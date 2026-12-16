import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { join } from "node:path";

import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";

// The release error reports carry (decision 0040): SENTRY_RELEASE, or the
// commit being built, or none.
function release(): string {
  if (process.env.SENTRY_RELEASE) return process.env.SENTRY_RELEASE;
  try {
    return execFileSync("git", ["rev-parse", "HEAD"], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  } catch {
    return "";
  }
}

// The GlobalError messages of one language. Next.js runs the build from
// this folder.
function globalError(locale: "en" | "fr"): unknown {
  return JSON.parse(readFileSync(join(process.cwd(), "messages", `${locale}.json`), "utf8")).GlobalError;
}

const nextConfig: NextConfig = {
  // The Docker image (web/Dockerfile) runs the standalone server; local
  // builds and Vercel keep the default output.
  ...(process.env.NEXT_OUTPUT === "standalone" ? { output: "standalone" as const } : {}),
  // Smaller responses and no framework fingerprint.
  poweredByHeader: false,
  reactStrictMode: true,
  // No Next.js button in the corner during development. Build errors still
  // show as an overlay.
  devIndicators: false,
  // A development server shared through a tunnel for a demo
  // (infra/zitadel/local/demo-share.py) is reached at another host name,
  // which `next dev` otherwise refuses.
  ...(process.env.DEMO_HOST ? { allowedDevOrigins: [process.env.DEMO_HOST] } : {}),
  // `next dev` would print what each server action is given, which while
  // adding an authenticator app includes its key (decision 0069).
  logging: { serverFunctions: false },
  experimental: {
    // An import's CSV file (up to 5 MB) and a post's picture (up to 8 MB,
    // Instagram's limit) go through server actions; the form's own bytes
    // need a little room.
    serverActions: { bodySizeLimit: "9mb" },
  },
  // Written into the build, so every page and route sees the same value
  // (src/lib/flags.ts). Changing it takes a new build.
  env: {
    ABUSE_EMAIL: process.env.ABUSE_EMAIL ?? "",
    NEXT_PUBLIC_SENTRY_RELEASE: release(),
    // The root error page has no translations loaded: its words, from
    // both message files, are written into the build instead of shipping
    // the whole files to the browser (src/app/global-error.tsx).
    WRIT_GLOBAL_ERROR: JSON.stringify({ en: globalError("en"), fr: globalError("fr") }),
  },
  async redirects() {
    // The waitlist closed; links to it lead to sign-up.
    return [{ source: "/:locale(en|fr)/waitlist", destination: "/:locale/signup", permanent: false }];
  },
  async headers() {
    return [
      {
        // The signed-in app is never framed, so it cannot be overlaid by
        // another site to trick a click.
        source: "/:locale(en|fr)/app/:path*",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
      {
        // The fictional dashboard and its feature screens are framed by
        // the landing, use-case and features pages, and by no other site.
        source: "/:locale(en|fr)/preview/:path*",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'self'" },
          { key: "X-Frame-Options", value: "SAMEORIGIN" },
        ],
      },
      {
        // A signup form's own page and the confirmation page are not
        // framed: a framed confirm button could be clicked by a trick.
        source: "/:locale(en|fr)/forms/:key",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
      {
        // A volunteer shift's page and its confirmation page are not
        // framed either (decision 0063).
        source: "/:locale(en|fr)/volunteer/:path*",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
      {
        // A petition's page and its confirmation page are not framed
        // either (decision 0068); only its embed page below is.
        source: "/:locale(en|fr)/petitions/:key",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
      {
        // An event's page and its confirmation page are not framed either
        // (decision 0071); only its embed page below is.
        source: "/:locale(en|fr)/events/:key",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
      {
        // A payment link's page is never framed: a framed pay button could
        // be clicked by a trick (decision 0088). Helcim's card form opens
        // inside it, which this does not limit.
        source: "/:locale(en|fr)/pay",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'none'" },
          { key: "X-Frame-Options", value: "DENY" },
        ],
      },
      {
        // The embed page is made to be framed by a tenant's own website,
        // whatever its address (decision 0045). It only asks someone to
        // sign up; nothing counts until they confirm from their email.
        source: "/:locale(en|fr)/forms/:key/embed",
        headers: [{ key: "Content-Security-Policy", value: "frame-ancestors *" }],
      },
      {
        // A petition's embed page, the same way (decision 0068): signing
        // there counts only once the person confirms from their email.
        source: "/:locale(en|fr)/petitions/:key/embed",
        headers: [{ key: "Content-Security-Policy", value: "frame-ancestors *" }],
      },
      {
        // An event's embed page, the same way (decision 0071): an answer
        // counts only once the person confirms from their email.
        source: "/:locale(en|fr)/events/:key/embed",
        headers: [{ key: "Content-Security-Policy", value: "frame-ancestors *" }],
      },
    ];
  },
};

// Sentry's build plugin (withSentryConfig) is not used: it would upload
// source maps to the error tracker's host, which is not chosen yet
// (decision 0040). The SDK reports errors without it.

// Finds the request configuration at src/i18n/request.ts.
const withNextIntl = createNextIntlPlugin();

export default withNextIntl(nextConfig);
