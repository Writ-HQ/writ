import { describe, expect, it } from "vitest";

import { accountPageUrl } from "./account-page";

describe("accountPageUrl", () => {
  it("is Zitadel's own-account page on the issuer's host", () => {
    expect(accountPageUrl(new URL("https://auth.example.test"))).toBe("https://auth.example.test/ui/console/users/me");
  });

  it("ignores any path on the issuer", () => {
    expect(accountPageUrl(new URL("https://auth.example.test/oauth/v2/"))).toBe("https://auth.example.test/ui/console/users/me");
  });
});
