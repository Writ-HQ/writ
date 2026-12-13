import { describe, expect, it } from "vitest";

import { USE_CASE_SLUGS, useCases } from "./use-cases";

// Every string in a value, with its path, for comparing languages.
function strings(value: unknown, path = ""): [string, string][] {
  if (typeof value === "string") return [[path, value]];
  if (Array.isArray(value)) return value.flatMap((v, i) => strings(v, `${path}[${i}]`));
  if (value && typeof value === "object") return Object.entries(value).flatMap(([k, v]) => strings(v, path ? `${path}.${k}` : k));
  return [];
}

describe("use-case pages", () => {
  it("has a page for each kind of organisation, keyed by its slug", () => {
    expect(Object.keys(useCases).sort()).toEqual([...USE_CASE_SLUGS].sort());
    for (const slug of USE_CASE_SLUGS) expect(useCases[slug].slug).toBe(slug);
  });

  it.each(USE_CASE_SLUGS)("%s has every block, the same shape in both languages", (slug) => {
    const uc = useCases[slug];
    expect(uc.icons).toHaveLength(6);
    expect(uc.featureLinks).toHaveLength(3);
    for (const href of uc.featureLinks) expect(href).toMatch(/^\/[a-z-]+$/);
    for (const locale of ["en", "fr"] as const) {
      const t = uc[locale];
      expect(t.stats).toHaveLength(4);
      expect(t.features).toHaveLength(3);
      for (const f of t.features) expect(f.bullets).toHaveLength(3);
      expect(t.marquee.rows).toHaveLength(2);
      expect(t.jobs.cards).toHaveLength(6);
      expect(t.faq).toHaveLength(5);
      for (const [path, value] of strings(t)) expect(value.trim(), `${slug}.${locale}.${path}`).not.toBe("");
    }
    const en = strings(uc.en).map(([p]) => p);
    expect(strings(uc.fr).map(([p]) => p)).toEqual(en);
  });

  it.each(USE_CASE_SLUGS)("%s is translated into French", (slug) => {
    const fr = new Map(strings(useCases[slug].fr));
    // Figures, names and codes may read the same; prose may not.
    const same = strings(useCases[slug].en).filter(([path, value]) => fr.get(path) === value && /[a-z]{4,} [a-z]{3,}/.test(value));
    expect(same).toEqual([]);
  });

  it("sends campaigns to the contact page, since they cannot sign up themselves", () => {
    expect(useCases.campaigns.cta).toBe("contact");
    for (const slug of USE_CASE_SLUGS.filter((s) => s !== "campaigns")) expect(useCases[slug].cta).toBe("start");
  });

  it("never promises payments, invoices or pipelines as built", () => {
    for (const slug of USE_CASE_SLUGS) {
      const text = strings(useCases[slug].en)
        // The FAQ may say what is not built.
        .filter(([path]) => !path.startsWith("faq"))
        .map(([, v]) => v)
        .join(" ");
      expect(text, slug).not.toMatch(/payment|invoice|pipeline|donation/i);
    }
  });
});
