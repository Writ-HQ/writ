import type { LogoKey } from "@/components/landing/brand-logos";

// What the landing page's moving band shows: what Writ does, then the
// social platforms its customers connect. Features have an outline icon and a
// translated name (Landing.band.features); platforms have their logo and
// their own name. Add or remove entries here, not in the component.
//
// Only what Writ does today is listed. AWS and Zitadel are left out by
// choice; they are still in subprocessors.ts.

export type FeatureKey =
  | "newsletters"
  | "casework"
  | "petitions"
  | "memberships"
  | "shifts"
  | "payments"
  | "forms"
  | "automations"
  | "tasks";

export type BandItem =
  | { kind: "feature"; key: FeatureKey }
  | {
      kind: "platform";
      /** The name as its owner writes it. Not translated. */
      name: string;
      logo: LogoKey;
    };

export const bandItems: BandItem[] = [
  { kind: "feature", key: "newsletters" },
  { kind: "feature", key: "casework" },
  { kind: "feature", key: "petitions" },
  { kind: "feature", key: "memberships" },
  { kind: "feature", key: "shifts" },
  { kind: "feature", key: "payments" },
  { kind: "feature", key: "forms" },
  { kind: "feature", key: "automations" },
  { kind: "feature", key: "tasks" },
  { kind: "platform", name: "Facebook", logo: "facebook" },
  { kind: "platform", name: "Instagram", logo: "instagram" },
];
