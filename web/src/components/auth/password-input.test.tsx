import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { NextIntlClientProvider } from "next-intl";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { PasswordInput } from "./password-input";

const html = (locale: "en" | "fr", messages: typeof en) =>
  renderToStaticMarkup(
    <NextIntlClientProvider locale={locale} messages={messages} timeZone="America/Toronto">
      <PasswordInput name="password" />
    </NextIntlClientProvider>,
  );

describe("PasswordInput", () => {
  it("starts hidden, with a button that does not send the form", () => {
    const got = html("en", en);
    expect(got).toContain('type="password"');
    expect(got).toMatch(/<button type="button" aria-label="Show password"/);
  });

  it("is labelled in French", () => {
    expect(html("fr", fr as typeof en)).toContain('aria-label="Afficher le mot de passe"');
  });

  it("is used for every password", () => {
    const src = join(import.meta.dirname, "..", "..");
    const plain = readdirSync(src, { recursive: true, encoding: "utf8" })
      .filter((file) => file.endsWith(".tsx") && !file.endsWith(".test.tsx"))
      .filter((file) => readFileSync(join(src, file), "utf8").includes('type="password"'));
    expect(plain).toEqual([]);
  });
});
