import { routing, type Locale } from "../../i18n/routing";

// Where a visitor goes after signing in. It arrives in a query string, so
// anyone can write a link that sets it: only a path on this site, under a
// locale, is accepted, which leaves no way to send someone elsewhere.

export function isLocale(value: unknown): value is Locale {
  return typeof value === "string" && (routing.locales as readonly string[]).includes(value);
}

/** The locale named in a query parameter, or the default. */
export function localeOr(value: string | null | undefined): Locale {
  return isLocale(value) ? value : routing.defaultLocale;
}

/** The app's home in a locale: where a visitor goes when nothing else fits. */
export function appHome(locale: Locale): string {
  return `/${locale}/app`;
}

/** The locale a path starts with, if any. */
export function localeOfPath(path: string): Locale | undefined {
  const first = path.split("/")[1];
  return isLocale(first) ? first : undefined;
}

/** True for /en/app, /fr/app and anything below them. */
export function isAppPath(pathname: string): boolean {
  return /^\/(?:en|fr)\/app(?:\/|$)/.test(pathname);
}

/**
 * Returns `value` if it is a same-site path under a supported locale (with
 * any query string), and the app's home in `locale` otherwise.
 */
export function safeReturnTo(value: string | null | undefined, locale: Locale): string {
  const fallback = appHome(locale);
  if (!value || value.length > 2048) return fallback;
  // A path, not a URL: one leading slash, then no slash or backslash (which
  // browsers read as "//", another host). No control characters.
  if (!value.startsWith("/") || value.startsWith("//") || value.includes("\\") || hasControlCharacter(value)) {
    return fallback;
  }
  let url: URL;
  try {
    url = new URL(value, "https://writ.invalid");
  } catch {
    return fallback;
  }
  if (url.origin !== "https://writ.invalid" || url.hash) return fallback;
  if (!localeOfPath(url.pathname)) return fallback;
  return url.pathname + url.search;
}

function hasControlCharacter(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const c = value.charCodeAt(i);
    if (c < 0x20 || c === 0x7f) return true;
  }
  return false;
}
