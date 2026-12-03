"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { timeZones, zoneName, type TimeZone } from "@/lib/workspace/time-zone";

import { Button } from "./button";
import { Field, Select } from "./field";

/**
 * The workspace's time zone: what "today" and "late" mean for its cases,
 * and the zone times are shown and scheduled in. Owners and admins change
 * it; everyone else sees it.
 */
export function WorkspaceClock({
  headingId,
  zone,
  canChange,
  save,
}: {
  headingId: string;
  zone: TimeZone;
  canChange: boolean;
  save: (locale: string, zone: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.clock");
  const locale = useLocale();
  const [chosen, setChosen] = useState<TimeZone>(zone);
  const { run, pending } = useAction(save);

  return (
    <div className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      <h2 id={headingId} className="text-[15px] font-semibold tracking-[-0.01em]">
        {t("title")}
      </h2>
      <p className="mt-0.5 max-w-2xl text-[13.5px] text-muted">{t("body")}</p>
      {canChange ? (
        <form
          className="mt-4 flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (chosen !== zone) void run([locale, chosen], t("saved"));
          }}
        >
          <Field label={t("label")} className="w-72 max-w-full">
            {(ids) => (
              <Select {...ids} value={chosen} onChange={(e) => setChosen(e.target.value as TimeZone)}>
                {timeZones.map((z) => (
                  <option key={z} value={z}>
                    {t(`zones.${zoneName(z)}`)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Button type="submit" pending={pending} disabled={chosen === zone}>
            {t("save")}
          </Button>
        </form>
      ) : (
        <p className="mt-3 text-[13.5px]">{t(`zones.${zoneName(zone)}`)}</p>
      )}
    </div>
  );
}
