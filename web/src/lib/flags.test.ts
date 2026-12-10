import { describe, expect, it } from "vitest";

import { parseAbuseEmail } from "./flags";

describe("parseAbuseEmail", () => {
  it("takes an address", () => {
    expect(parseAbuseEmail("abuse@writ.example")).toBe("abuse@writ.example");
    expect(parseAbuseEmail("  abuse@writ.example\n")).toBe("abuse@writ.example");
  });
  it("shows nothing until one is set", () => {
    expect(parseAbuseEmail(undefined)).toBeNull();
    expect(parseAbuseEmail("")).toBeNull();
  });
  it("refuses what is not an address", () => {
    expect(parseAbuseEmail("abuse")).toBeNull();
    expect(parseAbuseEmail("a b@writ.example")).toBeNull();
    expect(parseAbuseEmail("<script>@x.example")).toBeNull();
  });
});
