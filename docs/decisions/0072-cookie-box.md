# 0072: The cookie box on the public website

Date: 2026-12-12

## Decision

- **The public website asks visitors once** what they allow, in a box in
  the bottom corner (web/src/components/cookie-consent.tsx, in the
  locale layout). It never covers the page or blocks it. The choices are
  "Accept all" and "Necessary only", equal in size and weight.
- **The only optional thing is error reports from the browser** (Sentry,
  decision 0040). Writ's site sets no analytics, advertising or tracking
  cookies, so the box says so rather than offering choices that do
  nothing. The browser's Sentry SDK is loaded on the website only after
  "Accept all" (web/src/instrumentation-client.ts), and is closed at once
  if the visitor changes to "Necessary only".
- **The answer is kept in the cookie `writ-cookie-choice`** (`all` or
  `necessary`; 180 days; web/src/lib/consent.ts), listed in the cookie
  policy with NEXT_LOCALE. After 180 days the box asks again. "Cookie
  settings" in the footer shows it again at any time.
- **The box stays off the signed-in app** (/app), where error reports are
  part of the service under the terms and always on when configured; off
  /preview, which the home page frames; and off embed pages, which other
  organisations' websites frame. It shows on the sign-in pages and on the
  public forms, petitions and shift pages.

## Why

Quebec's Law 25 needs consent, off by default, for technology that
collects information about a visitor. PIPEDA expects it for anything a
visitor would not reasonably expect. Cookies needed for the site to work
need neither. Error reports are not needed for the site to work, so
the website asks. In the app the same reports are part of the service a
workspace signed up for.
