import { NextIntlClientProvider } from "next-intl";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { NewPasswordFields } from "./new-password-fields";

const rules = { min_length: 8, uppercase: true, lowercase: true, number: true, symbol: true };
const html = (locale: "en" | "fr", messages: typeof en) =>
  renderToStaticMarkup(
    <NextIntlClientProvider locale={locale} messages={messages} timeZone="America/Toronto">
      <NewPasswordFields rules={rules} label="Password" again="Password again" />
    </NextIntlClientProvider>,
  );

describe("NewPasswordFields", () => {
  it("starts with an empty strength bar and every rule still to meet", () => {
    const got = html("en", en);
    expect(got).toContain('data-password-strength="empty"');
    expect(got).toContain('aria-describedby="password-strength password-rules"');
    expect(got).not.toContain("data-met");
    expect(got).toContain("at least 8 characters");
    expect(got).not.toContain("Password strength:");
  });

  it("has every strength and tip in both languages", () => {
    for (const messages of [en, fr]) {
      const s = messages.Auth.reset.strength;
      expect([s.weak, s.fair, s.good, s.strong].every(Boolean)).toBe(true);
      expect(Object.keys(s.tips).sort()).toEqual(["common", "length", "longer", "lowercase", "number", "repeats", "symbol", "uppercase"]);
    }
    expect(html("fr", fr)).toContain("au moins 8 caractères");
  });
});
