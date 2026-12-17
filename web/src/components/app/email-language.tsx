"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { EMAIL_LANGUAGES, type EmailLanguage } from "@/lib/workspace/workspace";

import { Button } from "./button";
import { Field, Select } from "./field";

/**
 * The one language of every email Writ sends for the workspace: invitations,
 * reminders and notices (decision 0093). Mailings keep the languages they
 * are written in. Owners and admins change it; everyone else sees it.
 */
export function EmailLanguageSetting({
  headingId,
  language,
  canChange,
  save,
}: {
  headingId: string;
  language: EmailLanguage;
  canChange: boolean;
  save: (locale: string, language: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.emailLanguage");
  const locale = useLocale();
  const [chosen, setChosen] = useState<EmailLanguage>(language);
  const { run, pending } = useAction(save);

  return (
    <div className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      <h2 id={headingId} className="text-[16.5px] font-semibold tracking-[-0.01em]">
        {t("title")}
      </h2>
      <p className="mt-0.5 max-w-2xl text-[15px] text-muted">{t("body")}</p>
      {canChange ? (
        <form
          className="mt-4 flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (chosen !== language) void run([locale, chosen], t("saved"));
          }}
        >
          <Field label={t("label")} className="w-72 max-w-full">
            {(ids) => (
              <Select {...ids} value={chosen} onChange={(e) => setChosen(e.target.value as EmailLanguage)}>
                {EMAIL_LANGUAGES.map((l) => (
                  <option key={l} value={l}>
                    {t(`languages.${l}`)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Button type="submit" pending={pending} disabled={chosen === language}>
            {t("save")}
          </Button>
        </form>
      ) : (
        <p className="mt-3 text-[15px]">{t(`languages.${language}`)}</p>
      )}
    </div>
  );
}
