"use client";

import { useLocale, useTranslations } from "next-intl";

import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { assistantState, type Assistant } from "@/lib/workspace/assistants";

type Save = (locale: string, assistant: string, enabled: boolean) => Promise<ActionResult>;

/**
 * Each AI assistant with what it does and its switch (decision 0094).
 * Every one starts off; one Writ has not built yet says so and cannot be
 * turned on.
 */
export function AssistantList({ assistants, save }: { assistants: Assistant[]; save: Save }) {
  const t = useTranslations("App.assistants");
  const locale = useLocale();
  const { run, pending } = useAction(save);

  return (
    <ul className="flex flex-col gap-3">
      {assistants.map((a) => {
        const state = assistantState(a);
        const id = `assistant-${a.assistant}`;
        return (
          <li key={a.assistant} className="rounded-2xl bg-white p-5 ring-1 ring-line">
            <div className="flex items-start justify-between gap-4">
              <div>
                <h2 id={id} className="text-[16.5px] font-semibold">
                  {t(`kinds.${a.assistant}.title`)}
                </h2>
                <p className="mt-0.5 text-[15px] text-muted">{t(`kinds.${a.assistant}.what`)}</p>
                {state === "unavailable" && <p className="mt-2 text-[14.5px] text-muted">{t("notYet")}</p>}
              </div>
              <label className="flex shrink-0 cursor-pointer items-center gap-2 text-[15px] font-medium">
                <input
                  type="checkbox"
                  role="switch"
                  aria-labelledby={id}
                  className="size-4 accent-ink"
                  checked={a.enabled}
                  disabled={pending || state === "unavailable"}
                  onChange={(e) => void run([locale, a.assistant, e.target.checked], e.target.checked ? t("turnedOn") : t("turnedOff"))}
                />
                {a.enabled ? t("on") : t("off")}
              </label>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
