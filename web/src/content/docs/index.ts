import type { Locale } from "@/i18n/routing";

import { en } from "./en";
import { fr } from "./fr";
import type { Doc, DocSlug } from "./nav";

export const docs: Record<Locale, Record<DocSlug, Doc>> = { en, fr };
