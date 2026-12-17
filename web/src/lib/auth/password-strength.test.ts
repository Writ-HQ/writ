import { describe, expect, it } from "vitest";

import { checkPassword } from "./password-strength";

const rules = { min_length: 8, uppercase: true, lowercase: true, number: true, symbol: true };

describe("checkPassword", () => {
  it("shows nothing for nothing typed", () => {
    expect(checkPassword("", rules)).toMatchObject({ strength: "empty", score: 0, tip: null });
  });

  it("names the first thing the rules still need", () => {
    expect(checkPassword("abc", rules)).toMatchObject({ strength: "weak", tip: "length" });
    expect(checkPassword("abcdefgh", rules).tip).toBe("uppercase");
    expect(checkPassword("Abcdefg1", rules)).toMatchObject({ strength: "fair", score: 2, tip: "symbol" });
    expect(checkPassword("Abcdefg1", rules).needs.filter((n) => !n.met).map((n) => n.key)).toEqual(["symbol"]);
  });

  it("warns about passwords that are easy to guess, even within the rules", () => {
    expect(checkPassword("Password1!", rules)).toMatchObject({ strength: "weak", tip: "common" });
    expect(checkPassword("Qwerty12!x", rules).tip).toBe("common");
    expect(checkPassword("Zx9!4321ab", rules).tip).toBe("common");
    expect(checkPassword("Aa1!Aa1!Aa1!", rules)).toMatchObject({ strength: "weak", tip: "repeats" });
  });

  it("asks for more length, then calls it strong", () => {
    expect(checkPassword("Mk9!rtWq", rules)).toMatchObject({ strength: "good", score: 3, tip: "longer" });
    expect(checkPassword("Mk9!rtWq-Lbh7", rules)).toMatchObject({ strength: "strong", score: 4, tip: null });
  });

  it("counts letters beyond English", () => {
    expect(checkPassword("Écluse9!métro", rules).needs.every((n) => n.met)).toBe(true);
  });

  it("checks length alone without rules", () => {
    expect(checkPassword("short", undefined).needs).toEqual([{ key: "length", met: false }]);
  });
});
