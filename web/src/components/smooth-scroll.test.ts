import { describe, expect, it } from "vitest";

import { isSmooth } from "./smooth-scroll";

describe("smooth scrolling", () => {
  it("is on for the public pages", () => {
    for (const path of ["/en", "/fr/features", "/en/docs/sign-in", "/fr/security"]) expect(isSmooth(path), path).toBe(true);
  });

  it("is off in the signed-in app and in framed pages", () => {
    for (const path of ["/en/app", "/fr/app/contacts/42", "/en/forms/abc/embed", "/fr/petitions/xyz/embed"]) expect(isSmooth(path), path).toBe(false);
  });
});
