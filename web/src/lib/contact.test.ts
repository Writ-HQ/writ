import { describe, expect, it } from "vitest";

import { mailTo } from "./contact";

describe("mailTo", () => {
  it("fills in the address and the subject", () => {
    expect(mailTo("Pricing & plans", "hello@example.ca")).toBe("mailto:hello@example.ca?subject=Pricing%20%26%20plans");
  });

  it("keeps French accents and leaves the subject out when there is none", () => {
    expect(mailTo("Médias", "bonjour@example.ca")).toBe("mailto:bonjour@example.ca?subject=M%C3%A9dias");
    expect(mailTo(undefined, "hello@example.ca")).toBe("mailto:hello@example.ca");
  });
});
