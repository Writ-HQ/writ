"use client";

import { useFormatter, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import { useAction } from "@/lib/actions/use-action";
import type { ActionResult } from "@/lib/actions/result";
import {
  fromForm,
  MAX_AUTO_REPLY,
  preview,
  toForm,
  WEEKDAYS,
  type AutoReplies,
  type AutoReplyForm,
  type AutoReplyProblem,
} from "@/lib/inbox/auto-replies";

type Save = (locale: string, accountId: string, input: unknown) => Promise<ActionResult>;

// A Monday, to name the weekdays in the reader's language.
const MONDAY = Date.UTC(2026, 0, 5);

/**
 * One account's auto-replies. Owners and admins change them; everyone else
 * who reads the inbox sees them, read-only.
 */
export function AutoRepliesForm({
  locale,
  saved,
  canManage,
  save,
}: {
  locale: string;
  saved: AutoReplies;
  canManage: boolean;
  save: Save;
}) {
  const t = useTranslations("App.replies");
  const format = useFormatter();
  const [form, setForm] = useState<AutoReplyForm>(() => toForm(saved));
  const [problem, setProblem] = useState<AutoReplyProblem | null>(null);
  const { run, pending } = useAction(save);
  const set = <K extends keyof AutoReplyForm>(key: K, value: AutoReplyForm[K]) => {
    setForm((f) => ({ ...f, [key]: value }));
    setProblem(null);
  };
  const dayName = (d: number) => format.dateTime(new Date(MONDAY + (d - 1) * 86_400_000), { weekday: "long", timeZone: "UTC" });

  const submit = async () => {
    const got = fromForm(form);
    if (!got.ok) {
      setProblem(got.problem);
      return;
    }
    await run([locale, saved.account_id, got.body], t("saved"));
  };

  const texts = (kind: "instant" | "away") => {
    const en = kind === "instant" ? "instantEn" : "awayEn";
    const fr = kind === "instant" ? "instantFr" : "awayFr";
    const shown = preview(form[en], form[fr]);
    return (
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("english")}>
          {(ids) => (
            <Textarea {...ids} rows={3} maxLength={MAX_AUTO_REPLY} disabled={!canManage} value={form[en]} onChange={(e) => set(en, e.target.value)} />
          )}
        </Field>
        <Field label={t("french")}>
          {(ids) => (
            <Textarea {...ids} rows={3} maxLength={MAX_AUTO_REPLY} disabled={!canManage} value={form[fr]} onChange={(e) => set(fr, e.target.value)} />
          )}
        </Field>
        {shown && (
          <div className="sm:col-span-2">
            <p className="text-[14px] text-muted">{t("preview")}</p>
            <p className="mt-1 max-w-[85%] rounded-2xl bg-ink px-3.5 py-2.5 text-[15.5px] leading-[1.5] whitespace-pre-wrap text-white">{shown}</p>
          </div>
        )}
      </div>
    );
  };

  const toggle = (key: "instantOn" | "awayOn", label: string, hint: string) => (
    <label className="flex items-start gap-2.5">
      <input
        type="checkbox"
        className="mt-0.5 size-4 shrink-0 accent-ink"
        disabled={!canManage}
        checked={form[key]}
        onChange={(e) => set(key, e.target.checked)}
      />
      <span>
        <span className="text-[15.5px] font-medium">{label}</span>
        <span className="block text-[14px] text-muted">{hint}</span>
      </span>
    </label>
  );

  return (
    <form
      className="flex flex-col gap-6"
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <section className="flex flex-col gap-3">
        {toggle("instantOn", t("instant"), t("instantHint"))}
        {form.instantOn && texts("instant")}
      </section>

      <section className="flex flex-col gap-3">
        {toggle("awayOn", t("away"), t("awayHint"))}
        {form.awayOn && (
          <>
            {texts("away")}
            <fieldset className="flex flex-col gap-3">
              <legend className="mb-1 text-[14.5px] font-medium text-ink/80">{t("hours")}</legend>
              <div className="flex flex-wrap gap-2">
                {WEEKDAYS.map((d) => {
                  const on = form.days.includes(d);
                  return (
                    <label key={d} className={`cursor-pointer rounded-full px-3 py-1 text-[14.5px] ring-1 ${on ? "bg-ink text-white ring-ink" : "ring-line"}`}>
                      <input
                        type="checkbox"
                        className="sr-only"
                        disabled={!canManage}
                        checked={on}
                        onChange={(e) => set("days", e.target.checked ? [...form.days, d] : form.days.filter((x) => x !== d))}
                      />
                      {dayName(d)}
                    </label>
                  );
                })}
              </div>
              <div className="flex flex-wrap items-end gap-3">
                <Field label={t("opens")}>
                  {(ids) => <Input {...ids} type="time" disabled={!canManage} value={form.opens} onChange={(e) => set("opens", e.target.value)} />}
                </Field>
                <Field label={t("closes")}>
                  {(ids) => <Input {...ids} type="time" disabled={!canManage} value={form.closes} onChange={(e) => set("closes", e.target.value)} />}
                </Field>
              </div>
              <p className="text-[14px] text-muted">{t("hoursHint")}</p>
            </fieldset>
          </>
        )}
      </section>

      {problem && (
        <p role="alert" className="text-[14.5px] text-bad">
          {t(`problems.${problem}`)}
        </p>
      )}
      {canManage && (
        <div>
          <Button type="submit" variant="primary" pending={pending}>
            {t("save")}
          </Button>
        </div>
      )}
    </form>
  );
}
