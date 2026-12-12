import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { LEGAL_DOCS } from "../../content/legal/types";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { TERMS_DOCS } from "./terms-docs";

const read = (file: string) => readFileSync(join(import.meta.dirname, file), "utf8");

describe("TermsDialog", () => {
  it("links only to legal pages that exist", () => {
    for (const { href } of TERMS_DOCS) expect(LEGAL_DOCS as readonly string[]).toContain(href.slice(1));
  });

  it("names each page as the page itself is titled", () => {
    expect(TERMS_DOCS.map(({ key }) => en.Auth.terms[key].title)).toEqual(["Terms of service", "Privacy policy", "Acceptable use policy"]);
    expect(TERMS_DOCS.map(({ key }) => fr.Auth.terms[key].title)).toEqual([
      "Conditions d’utilisation",
      "Politique de confidentialité",
      "Politique d’utilisation acceptable",
    ]);
  });

  // Both ways of making an account ask first: the sign-up form before the
  // code is sent, and the Google, Microsoft or Facebook form before it creates.
  it("stands before every way of creating an account", () => {
    const signUp = read("sign-up-form.tsx");
    expect(signUp).toContain("<TermsDialog");
    expect(signUp).toMatch(/if \(agreed\) start\(\);\s*else setAsking\(true\);/);
    const provider = read("provider-unlinked.tsx");
    expect(provider).toContain("<TermsDialog");
    expect(provider).toMatch(/onAgree=\{\(\) => onCreate\(person\)\}/);
    expect(provider.match(/onCreate\(/g)).toHaveLength(1);
  });
});
