"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Select } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { districtName, MAX_DISTRICT_QUERY, type District, type DistrictSet, type PlacedDistrict } from "@/lib/places/places";

/**
 * The workspace's own riding (decision 0075): the one it serves or runs
 * in. Lists and exports use its set of boundaries. Owners and admins
 * choose it from the sets Writ has loaded; everyone else sees it.
 */
export function RidingSetting({
  headingId,
  riding,
  sets,
  canChange,
  save,
  find,
}: {
  headingId: string;
  riding: PlacedDistrict | null;
  sets: DistrictSet[];
  canChange: boolean;
  save: (locale: string, districtId: string | null) => Promise<ActionResult>;
  find: (locale: string, setId: string, query: string) => Promise<ActionResult<District[]>>;
}) {
  const t = useTranslations("App.riding");
  const locale = useLocale();
  const [setId, setSetId] = useState(riding?.set.id ?? sets[0]?.id ?? "");
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<District[] | null>(null);
  const saving = useAction(save);
  const searching = useAction(find);

  const setLabel = (s: DistrictSet) => (locale === "fr" ? s.name_fr : s.name_en);

  return (
    <div className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      <h2 id={headingId} className="text-[16px] font-semibold tracking-[-0.01em]">
        {t("title")}
      </h2>
      <p className="mt-0.5 max-w-2xl text-[14.5px] text-muted">{t("body")}</p>
      <p className="mt-3 text-[14.5px]">
        {riding ? t("current", { riding: districtName(riding, locale), set: locale === "fr" ? riding.set.name_fr : riding.set.name_en }) : t("none")}
      </p>
      {canChange && riding && (
        <Button className="mt-2" variant="ghost" pending={saving.pending} onClick={() => void saving.run([locale, null], t("cleared"))}>
          {t("clear")}
        </Button>
      )}
      {canChange && sets.length === 0 && <p className="mt-3 text-[14px] text-muted">{t("noBoundaries")}</p>}
      {canChange && sets.length > 0 && (
        <form
          className="mt-4 flex flex-wrap items-end gap-2"
          onSubmit={async (e) => {
            e.preventDefault();
            const result = await searching.run([locale, setId, query]);
            setFound(result.ok ? result.data : null);
          }}
        >
          <Field label={t("set")} className="w-72 max-w-full">
            {(ids) => (
              <Select
                {...ids}
                value={setId}
                onChange={(e) => {
                  setSetId(e.target.value);
                  setFound(null);
                }}
              >
                {sets.map((s) => (
                  <option key={s.id} value={s.id}>
                    {setLabel(s)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Field label={t("search")} className="w-72 max-w-full">
            {(ids) => <Input {...ids} value={query} maxLength={MAX_DISTRICT_QUERY} onChange={(e) => setQuery(e.target.value)} />}
          </Field>
          <Button type="submit" pending={searching.pending}>
            {t("find")}
          </Button>
        </form>
      )}
      {found && (
        <div className="mt-3">
          {found.length === 0 ? (
            <p className="text-[14px] text-muted">{t("noMatch")}</p>
          ) : (
            <ul className="max-h-72 divide-y divide-line overflow-y-auto rounded-xl ring-1 ring-line" aria-label={t("matches")}>
              {found.map((d) => (
                <li key={d.id} className="flex items-center justify-between gap-3 px-3 py-2 text-[14.5px]">
                  <span>{districtName(d, locale)}</span>
                  <Button
                    size="sm"
                    disabled={riding?.id === d.id}
                    pending={saving.pending}
                    onClick={async () => {
                      const result = await saving.run([locale, d.id], t("saved"));
                      if (result.ok) setFound(null);
                    }}
                  >
                    {riding?.id === d.id ? t("chosen") : t("choose")}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}
