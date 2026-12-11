import type { Locale } from "@/i18n/routing";

import { en } from "./en";
import { fr } from "./fr";
import { LEGAL_DOCS, type LegalDoc, type LegalSlug } from "./types";

export const legalDocs: Record<Locale, Record<LegalSlug, LegalDoc>> = { en, fr };

/** Every legal page's title in one language. */
export function legalTitles(locale: Locale): Record<LegalSlug, string> {
  return Object.fromEntries(LEGAL_DOCS.map((slug) => [slug, legalDocs[locale][slug].title])) as Record<LegalSlug, string>;
}
