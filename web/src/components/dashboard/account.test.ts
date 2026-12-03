import { describe, expect, it } from "vitest";

import { accountFrom, firstName } from "./account";

// Fictional people only.
describe("accountFrom", () => {
  it("uses the name and email the API returned", () => {
    expect(accountFrom({ display_name: "Sam Example", email: "sam.example@example.test" })).toEqual({
      name: "Sam Example",
      email: "sam.example@example.test",
      initials: "SE",
    });
  });

  it("takes the first and last initials of a longer name", () => {
    expect(accountFrom({ display_name: "Marie-Claire de la Fontaine", email: null }).initials).toBe("MF");
  });

  it("falls back to the email address when there is no name", () => {
    const account = accountFrom({ display_name: "  ", email: "alex.tremblay@example.test" });
    expect(account).toEqual({ name: "", email: "alex.tremblay@example.test", initials: "AT" });
    expect(firstName(account)).toBe("");
  });

  it("copes with neither", () => {
    expect(accountFrom({ display_name: "", email: null })).toEqual({ name: "", email: "", initials: "?" });
  });

  it("handles accented initials", () => {
    expect(accountFrom({ display_name: "Élise Ouellet", email: null }).initials).toBe("ÉO");
  });
});

describe("firstName", () => {
  it("is the first word of the name", () => {
    expect(firstName({ name: "Sam Example", email: "", initials: "SE" })).toBe("Sam");
  });
});
