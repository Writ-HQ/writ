// Sign-in settings, read from the environment on the server. Nothing here
// is NEXT_PUBLIC_: the browser never sees the issuer, the client ID or the
// session keys. See docs/decisions/0011-web-sign-in.md.

export type AuthConfig = {
  /** This site's own origin, from which every redirect URI is built. */
  appUrl: URL;
  /** The OpenID Connect issuer (Zitadel), exactly as in its tokens. */
  issuer: URL;
  clientId: string;
  /** Session encryption keys. The first encrypts; all of them decrypt. */
  keys: Uint8Array[];
  /** True when the site is served over https: cookies are then Secure. */
  secure: boolean;
};

export type AuthConfigResult = { ok: true; config: AuthConfig } | { ok: false; problems: string[] };

type Env = Record<string, string | undefined>;

/** Bytes in each session key: 256 bits for A256GCM. */
export const KEY_BYTES = 32;

/**
 * Reads the sign-in settings. Returns the problems instead of throwing, so
 * that a missing setting makes sign-in say it is not set up rather than
 * crash, and never lets anyone in.
 */
export function readAuthConfig(env: Env = process.env): AuthConfigResult {
  const problems: string[] = [];

  const appUrl = parseOrigin(appUrlFrom(env), "APP_URL", problems);
  const issuer = parseUrl(env.OIDC_ISSUER, "OIDC_ISSUER", problems);
  const clientId = env.OIDC_CLIENT_ID?.trim() ?? "";
  if (!clientId) problems.push("OIDC_CLIENT_ID is not set");
  const keys = parseKeys(env.SESSION_SECRET, problems);

  if (issuer && issuer.protocol !== "https:" && !isLoopback(issuer)) {
    problems.push("OIDC_ISSUER must use https");
  }
  if (appUrl && appUrl.protocol !== "https:" && !isLoopback(appUrl)) {
    problems.push("APP_URL must use https unless it is localhost");
  }

  if (problems.length > 0 || !appUrl || !issuer) return { ok: false, problems };
  return { ok: true, config: { appUrl, issuer, clientId, keys, secure: appUrl.protocol === "https:" } };
}

// APP_URL, or on a Vercel preview without one, the branch's stable URL
// (set by Vercel, not by the request), so that a preview whose branch URL
// is registered in Zitadel can sign in without its own setting.
function appUrlFrom(env: Env): string | undefined {
  if (env.APP_URL?.trim()) return env.APP_URL.trim();
  if (env.VERCEL_ENV === "preview" && env.VERCEL_BRANCH_URL) return `https://${env.VERCEL_BRANCH_URL}`;
  return undefined;
}

function parseUrl(value: string | undefined, name: string, problems: string[]): URL | undefined {
  if (!value?.trim()) {
    problems.push(`${name} is not set`);
    return undefined;
  }
  try {
    return new URL(value.trim());
  } catch {
    problems.push(`${name} is not a URL`);
    return undefined;
  }
}

function parseOrigin(value: string | undefined, name: string, problems: string[]): URL | undefined {
  const url = parseUrl(value, name, problems);
  if (!url) return undefined;
  if (url.pathname !== "/" || url.search || url.hash) {
    problems.push(`${name} must be an origin only, such as https://app.example.ca`);
    return undefined;
  }
  return url;
}

function parseKeys(value: string | undefined, problems: string[]): Uint8Array[] {
  const parts = (value ?? "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
  if (parts.length === 0) {
    problems.push("SESSION_SECRET is not set");
    return [];
  }
  const keys: Uint8Array[] = [];
  for (const [i, part] of parts.entries()) {
    // Base64 or base64url (Node decodes both), such as the output of
    // `openssl rand -base64 32`.
    const bytes = /^[A-Za-z0-9+/_-]+={0,2}$/.test(part) ? Buffer.from(part, "base64") : Buffer.alloc(0);
    if (bytes.length !== KEY_BYTES) {
      problems.push(`SESSION_SECRET key ${i + 1} must be ${KEY_BYTES} random bytes, base64-encoded`);
      continue;
    }
    keys.push(new Uint8Array(bytes));
  }
  return keys;
}

function isLoopback(url: URL): boolean {
  return url.hostname === "localhost" || url.hostname === "127.0.0.1" || url.hostname === "[::1]";
}
