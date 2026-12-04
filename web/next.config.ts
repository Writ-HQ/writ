import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";

const nextConfig: NextConfig = {
  // Smaller responses and no framework fingerprint.
  poweredByHeader: false,
  reactStrictMode: true,
  // No Next.js button in the corner during development. Build errors still
  // show as an overlay.
  devIndicators: false,
  experimental: {
    // An import's CSV file (up to 5 MB) and a post's picture (up to 8 MB,
    // Instagram's limit) go through server actions; the form's own bytes
    // need a little room.
    serverActions: { bodySizeLimit: "9mb" },
  },
  // Written into the build, so every page and route sees the same value
  // (src/lib/flags.ts). Changing it takes a new build.
  env: {
    AUTH_PAGES_ENABLED: process.env.AUTH_PAGES_ENABLED === "true" ? "true" : "false",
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
        // The fictional dashboard is framed by the landing page's hero, and
        // by no other site.
        source: "/:locale(en|fr)/preview",
        headers: [
          { key: "Content-Security-Policy", value: "frame-ancestors 'self'" },
          { key: "X-Frame-Options", value: "SAMEORIGIN" },
        ],
      },
    ];
  },
};

// Finds the request configuration at src/i18n/request.ts.
const withNextIntl = createNextIntlPlugin();

export default withNextIntl(nextConfig);
