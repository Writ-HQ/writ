import { useLocale, useTranslations } from "next-intl";

import { districtName, mainDistrict, type HouseholdPlace } from "@/lib/places/places";

/**
 * The riding a household is in and how Writ placed its address (decision
 * 0075): by its civic number, the nearest number on its street, or only
 * its postal area. Writ places addresses itself, from open data, within
 * ten minutes of a change.
 */
export function HouseholdRiding({ place, ridingSetId }: { place: HouseholdPlace; ridingSetId: string | null }) {
  const t = useTranslations("App.person.place");
  const locale = useLocale();
  const district = mainDistrict(place, ridingSetId);
  return (
    <div className="mt-3 text-[14.5px]">
      <p>
        <span className="text-muted">{t("riding")} </span>
        {district ? districtName(district, locale) : place.accuracy === "pending" ? t("pending") : t("unknown")}
      </p>
      {place.accuracy !== "pending" && <p className="mt-0.5 text-muted">{t(`accuracy.${place.accuracy}`)}</p>}
    </div>
  );
}
