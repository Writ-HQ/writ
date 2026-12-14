import { describe, expect, it } from "vitest";

import { plainSpaces } from "./plain-spaces";

describe("plainSpaces", () => {
  it("makes no-break, thin and narrow no-break spaces plain", () => {
    expect(plainSpaces("7:00 – 9:00 PM EST")).toBe("7:00 – 9:00 PM EST");
  });

  it("leaves other text alone", () => {
    expect(plainSpaces("jeu. 17 déc. 2026, 19 h 00 – 21 h 00 HNE")).toBe("jeu. 17 déc. 2026, 19 h 00 – 21 h 00 HNE");
  });

  it("gives the same text whatever spaces Intl chose", () => {
    const zone = "America/Toronto";
    const options = { hour: "numeric", minute: "2-digit", timeZone: zone } as const;
    const range = new Intl.DateTimeFormat("en-CA", options).formatRange(new Date("2026-12-18T00:00:00Z"), new Date("2026-12-18T02:00:00Z"));
    expect(plainSpaces(range)).not.toMatch(/[   ]/);
  });
});
