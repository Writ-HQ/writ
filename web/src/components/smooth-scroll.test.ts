import { describe, expect, it } from "vitest";

import { isSmooth } from "./smooth-scroll";

describe("smooth scrolling", () => {
  it("is on for the public pages", () => {
    for (const path of ["/en", "/fr/features", "/en/docs/sign-in", "/fr/security"]) expect(isSmooth(path), path).toBe(true);
  });

  it("is on in the signed-in app", () => {
    for (const path of ["/en/app", "/fr/app/contacts/42", "/en/app/integrations"]) expect(isSmooth(path), path).toBe(true);
  });

  it("is off in framed pages", () => {
    for (const path of ["/en/forms/abc/embed", "/fr/petitions/xyz/embed"]) expect(isSmooth(path), path).toBe(false);
  });
});
