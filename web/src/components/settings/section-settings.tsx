"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { ChosenSection } from "@/lib/workspace/workspace";

import { SettingsCard } from "./settings-card";

/**
 * The sections the workspace shows in the sidebar (decision 0066): owners
 * and admins switch them on and off. Overview, Contacts and Settings are
 * always shown, and hiding a section takes no one's access away.
 */
export function SectionSettings({
  headingId,
  choosable,
  shown,
  save,
}: {
  headingId: string;
  /** The sections this workspace may have, in sidebar order. */
  choosable: readonly ChosenSection[];
  /** Those shown now; null for every one. */
  shown: readonly ChosenSection[] | null;
  save: (locale: string, chosen: string[]) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.settings.sections");
  const nav = useTranslations("Dashboard.nav");
  const locale = useLocale();
  const [chosen, setChosen] = useState<ReadonlySet<ChosenSection>>(() => new Set(shown ?? choosable));
  const { run, pending } = useAction(save);
  const changed = choosable.some((s) => chosen.has(s) !== (shown === null || shown.includes(s)));

  const toggle = (s: ChosenSection) =>
    setChosen((prev) => {
      const next = new Set(prev);
      if (next.has(s)) next.delete(s);
      else next.add(s);
      return next;
    });

  return (
    <SettingsCard headingId={headingId} title={t("title")} body={t("body")}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void run([locale, choosable.filter((s) => chosen.has(s))], t("saved"));
        }}
      >
        <fieldset>
          <legend className="sr-only">{t("title")}</legend>
          <div className="grid gap-2 sm:grid-cols-2">
            {choosable.map((s) => (
              <label key={s} className="flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-[13.5px] hover:bg-panel">
                <input type="checkbox" className="size-4 shrink-0 accent-ink" checked={chosen.has(s)} onChange={() => toggle(s)} />
                {nav(s)}
              </label>
            ))}
          </div>
        </fieldset>
        <p className="mt-3 text-[12.5px] text-muted">{t("always")}</p>
        <div className="mt-4">
          <Button type="submit" variant="primary" pending={pending} disabled={!changed}>
            {t("save")}
          </Button>
        </div>
      </form>
    </SettingsCard>
  );
}
