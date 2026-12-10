"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";

import { Button } from "@/components/app/button";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import {
  AUTO_BODY_MAX,
  AUTO_SUBJECT_MAX,
  toAutomaticInput,
  toFormValues,
  writesOwnText,
  type AutomaticFormValues,
  type AutomaticProblem,
  type AutomaticMessage,
} from "@/lib/email/automatic";

import { useMailAction } from "./use-mail-action";

type Save = (locale: string, kind: string, body: unknown) => Promise<ActionResult>;
export type DateField = { id: string; label: string };

/**
 * One switch (decision 0051): what it does in a sentence, on or off, and
 * for the welcome and birthday emails what they say in each language.
 * Every switch starts off.
 */
export function AutomaticMessageCard({ message, dateFields, save }: { message: AutomaticMessage; dateFields: DateField[]; save: Save }) {
  const t = useTranslations("App.email.automatic");
  const format = useFormatter();
  const locale = useLocale();
  const run = useMailAction(save, "settings");
  const form = useForm<AutomaticFormValues>({ defaultValues: toFormValues(message) });
  const [problems, setProblems] = useState<Record<string, AutomaticProblem>>({});
  const kind = message.kind;
  const own = writesOwnText(kind);
  const enabled = useWatch({ control: form.control, name: "enabled" });

  const submit = form.handleSubmit(async (values) => {
    const built = toAutomaticInput(kind, values);
    if (!built.ok) {
      setProblems(built.problems);
      return;
    }
    setProblems({});
    const result = await run.run([locale, kind, built.input], t("saved"));
    if (result.ok) form.reset(values);
  });
  const problem = (name: string) => (problems[name] ? t(`problems.${problems[name]}`) : undefined);

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4" aria-labelledby={`automatic-${kind}`}>
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 id={`automatic-${kind}`} className="text-[15px] font-semibold">
            {t(`${kind}.title`)}
          </h2>
          <p className="mt-0.5 text-[13.5px] text-muted">{t(`${kind}.what`)}</p>
        </div>
        <label className="flex shrink-0 cursor-pointer items-center gap-2 text-[13.5px] font-medium">
          <input type="checkbox" role="switch" className="size-4 accent-ink" {...form.register("enabled")} />
          {enabled ? t("on") : t("off")}
        </label>
      </div>

      {kind === "birthday" && (
        <Field label={t("birthday.field")} hint={dateFields.length ? t("birthday.fieldHint") : t("birthday.noFields")} error={problem("fieldId")}>
          {(ids) => (
            <Select {...ids} {...form.register("fieldId")} disabled={!dateFields.length}>
              <option value="">{t("birthday.choose")}</option>
              {dateFields.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.label}
                </option>
              ))}
            </Select>
          )}
        </Field>
      )}

      {own ? (
        <div className="grid gap-4 lg:grid-cols-2">
          {(["en", "fr"] as const).map((lang) => (
            <fieldset key={lang} className="flex flex-col gap-3">
              <legend className="mb-1 text-[13px] font-semibold">{t(`language.${lang}`)}</legend>
              <Field label={t("subject")} error={problem(`${lang}Subject`)}>
                {(ids) => <Input maxLength={AUTO_SUBJECT_MAX} {...ids} {...form.register(lang === "en" ? "enSubject" : "frSubject")} />}
              </Field>
              <Field label={t("body")} hint={kind === "membership_ending" ? t("membership_ending.bodyHint") : t("bodyHint")} error={problem(`${lang}Body`)}>
                {(ids) => <Textarea rows={6} maxLength={AUTO_BODY_MAX} {...ids} {...form.register(lang === "en" ? "enBody" : "frBody")} />}
              </Field>
            </fieldset>
          ))}
        </div>
      ) : (
        <p className="text-[13.5px] text-muted">{t("case_quiet.wording")}</p>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-[12.5px] text-muted">
          {t("sent", { count: message.sent_last_30_days })}
          {message.updated_at && <> · {t("updated", { when: format.dateTime(new Date(message.updated_at), { dateStyle: "medium" }) })}</>}
        </p>
        <Button type="submit" variant="primary" pending={run.pending} disabled={!form.formState.isDirty}>
          {t("save")}
        </Button>
      </div>
    </form>
  );
}
