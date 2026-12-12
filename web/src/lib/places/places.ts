import type { components } from "../api/schema.gen";

// Ridings and where Writ placed a household (decision 0075). Writ places
// addresses itself, from open data; it never shows a household's
// coordinates, only how it was placed and its ridings.

export type DistrictSet = components["schemas"]["DistrictSet"];
export type District = components["schemas"]["District"];
export type PlacedDistrict = components["schemas"]["PlacedDistrict"];
export type HouseholdPlace = components["schemas"]["HouseholdPlace"];
export type Accuracy = HouseholdPlace["accuracy"];

/** A riding's name in the reader's language. */
export function districtName(d: { name_en: string; name_fr: string }, locale: string): string {
  return locale === "fr" ? d.name_fr : d.name_en;
}

/** The riding a household is in for the set the workspace cares about: its own riding's set, else the newest federal set. */
export function mainDistrict(place: HouseholdPlace, ridingSetId: string | null): PlacedDistrict | null {
  if (ridingSetId) return place.districts.find((d) => d.set.id === ridingSetId) ?? null;
  const federal = place.districts.filter((d) => d.set.level === "federal").sort((a, b) => b.set.effective_on.localeCompare(a.set.effective_on));
  return federal[0] ?? place.districts[0] ?? null;
}

/** The longest search for a riding's name the API takes. */
export const MAX_DISTRICT_QUERY = 100;
