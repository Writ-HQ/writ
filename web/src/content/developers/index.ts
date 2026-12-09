import type { Locale } from "@/i18n/routing";

import { en } from "./en";
import { fr } from "./fr";
import type { DevGuide } from "./types";

export const devGuides: Record<Locale, DevGuide> = { en, fr };
