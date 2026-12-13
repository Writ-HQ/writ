import { describe, expect, it } from "vitest";

import { CONSENT_COOKIE, consentBoxHidden, consentCookie, errorReportsAllowed, readConsent } from "./consent";

describe("readConsent", () => {
  it("reads the choice among other cookies", () => {
    expect(readConsent(`NEXT_LOCALE=fr; ${CONSENT_COOKIE}=all; x=1`)).toBe("all");
    expect(readConsent(`${CONSENT_COOKIE}=necessary`)).toBe("necessary");
  });
  it("is null without a choice or with an unknown one", () => {
    expect(readConsent("")).toBeNull();
    expect(readConsent("NEXT_LOCALE=en")).toBeNull();
    expect(readConsent(`${CONSENT_COOKIE}=yes`)).toBeNull();
    expect(readConsent(`${CONSENT_COOKIE}x=all`)).toBeNull();
  });
});

describe("consentCookie", () => {
  it("keeps the choice for 180 days on the whole site", () => {
    expect(consentCookie("all", false)).toBe(`${CONSENT_COOKIE}=all; Path=/; Max-Age=15552000; SameSite=Lax`);
    expect(consentCookie("necessary", true)).toMatch(/; Secure$/);
  });
  it("round-trips", () => {
    const [set = ""] = consentCookie("necessary", true).split(";");
    expect(readConsent(set)).toBe("necessary");
  });
});

describe("consentBoxHidden", () => {
  it("shows on the public website", () => {
    for (const p of ["/en", "/fr", "/en/privacy", "/fr/cookies", "/en/login", "/en/forms/abc", "/en/petitions/abc", "/en/application"]) {
      expect(consentBoxHidden(p), p).toBe(false);
    }
  });
  it("stays off the app, the framed preview and embeds", () => {
    for (const p of ["/en/app", "/fr/app/contacts", "/en/preview", "/fr/preview/casework", "/en/forms/abc/embed", "/fr/petitions/abc/embed"]) {
      expect(consentBoxHidden(p), p).toBe(true);
    }
  });
});

describe("errorReportsAllowed", () => {
  it("needs the visitor's yes on the website", () => {
    expect(errorReportsAllowed("/en", "")).toBe(false);
    expect(errorReportsAllowed("/en", `${CONSENT_COOKIE}=necessary`)).toBe(false);
    expect(errorReportsAllowed("/en", `${CONSENT_COOKIE}=all`)).toBe(true);
  });
  it("is part of the service in the app", () => {
    expect(errorReportsAllowed("/fr/app/casework", "")).toBe(true);
  });
});
