import { describe, expect, it } from "vitest";

import { districtName, mainDistrict, type HouseholdPlace, type PlacedDistrict } from "./places";

function district(id: string, setId: string, level: "federal" | "provincial", effective: string): PlacedDistrict {
  return {
    id,
    code: id,
    name_en: `Riding ${id}`,
    name_fr: `Circonscription ${id}`,
    set: { id: setId, level, province: level === "federal" ? null : "ON", name_en: "Set", name_fr: "Ensemble", effective_on: effective, source: "x", licence: "y", districts: 0 },
  };
}

describe("places", () => {
  const place: HouseholdPlace = {
    accuracy: "address",
    placed_at: "2026-12-01T00:00:00Z",
    districts: [district("p", "ontario", "provincial", "2022-06-02"), district("old", "fed2013", "federal", "2015-10-19"), district("new", "fed2023", "federal", "2025-04-28")],
  };

  it("names a riding in the reader's language", () => {
    expect(districtName(place.districts[0]!, "fr")).toBe("Circonscription p");
    expect(districtName(place.districts[0]!, "en")).toBe("Riding p");
  });

  it("shows the riding of the workspace's own set, or the newest federal one", () => {
    expect(mainDistrict(place, "ontario")?.id).toBe("p");
    expect(mainDistrict(place, null)?.id).toBe("new");
    expect(mainDistrict(place, "unknown")).toBeNull();
    expect(mainDistrict({ accuracy: "none", districts: [] }, null)).toBeNull();
  });
});
