"use client";

import { useLocale, useTranslations } from "next-intl";
import { useId, useState, useTransition } from "react";

import { Button } from "@/components/app/button";
import { Field, Input } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import type { ActionResult } from "@/lib/actions/result";
import { mailingPictureSrc, PICTURE_ALT_MAX, type Lang, type Mailing } from "@/lib/email/email";

type Problem = "empty" | "too_large" | "not_picture" | "failed";
type Alt = Record<Lang, string>;

/**
 * A draft's picture, shown above its words in every email (decision 0052):
 * add one, replace it or take it away, and describe it in each language for
 * people who can't see it. The picture goes inside the email, so opening
 * one fetches nothing.
 */
export function MailingPicture({
  mailingId,
  picture,
  set,
  remove,
  update,
}: {
  mailingId: string;
  picture: Mailing["picture"];
  set: (locale: string, id: string, form: FormData) => Promise<ActionResult | { ok: false; error: "file"; problem: Exclude<Problem, "failed"> }>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  update: (locale: string, id: string, body: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.email.picture");
  const locale = useLocale();
  const inputId = useId();
  const [pending, start] = useTransition();
  const [problem, setProblem] = useState<Problem | null>(null);
  const saved: Alt = { en: picture?.alt.en ?? "", fr: picture?.alt.fr ?? "" };
  const [alt, setAlt] = useState<Alt>(saved);
  const [altSaved, setAltSaved] = useState(false);
  const altChanged = alt.en.trim() !== saved.en || alt.fr.trim() !== saved.fr;
  const altBad = (l: Lang) => alt[l].length > PICTURE_ALT_MAX || /[\r\n]/.test(alt[l]);

  const act = (run: () => Promise<{ ok: boolean; error?: string; problem?: Exclude<Problem, "failed"> }>) => {
    setProblem(null);
    setAltSaved(false);
    start(async () => {
      try {
        const got = await run();
        if (!got.ok) setProblem(got.error === "file" && got.problem ? got.problem : got.error === "validation_failed" ? "not_picture" : "failed");
      } catch {
        setProblem("failed");
      }
    });
  };
  const upload = (files: FileList | null) => {
    const file = files?.[0];
    if (!file) return;
    const form = new FormData();
    form.set("file", file);
    act(() => set(locale, mailingId, form) as Promise<{ ok: boolean; error?: string; problem?: Exclude<Problem, "failed"> }>);
  };
  const saveAlt = () => {
    setProblem(null);
    start(async () => {
      try {
        const got = await update(locale, mailingId, { picture_alt: { en: alt.en.trim(), fr: alt.fr.trim() } });
        if (got.ok) setAltSaved(true);
        else setProblem("failed");
      } catch {
        setProblem("failed");
      }
    });
  };

  return (
    <Card title={t("title")} hint={t("hint")}>
      {picture ? (
        <div className="flex flex-wrap items-center gap-4">
          {/* eslint-disable-next-line @next/next/no-img-element -- comes through the app's own route, which holds the token */}
          <img
            src={mailingPictureSrc(locale, mailingId, picture.id)}
            alt=""
            width={picture.width}
            height={picture.height}
            className="h-24 w-auto rounded-lg object-cover ring-1 ring-line"
          />
          <p className="text-[13px] text-muted">{t("size", { width: picture.width, height: picture.height })}</p>
        </div>
      ) : (
        <p className="text-[13.5px] text-muted">{t("none")}</p>
      )}
      <div className="mt-4 flex flex-wrap items-center gap-2">
        <label
          htmlFor={inputId}
          className={`inline-flex h-9 cursor-pointer items-center rounded-lg px-3 text-[13.5px] font-medium ring-1 ring-line hover:bg-panel has-focus-visible:ring-2 has-focus-visible:ring-accent/40 ${pending ? "pointer-events-none opacity-60" : ""}`}
        >
          {pending ? t("working") : picture ? t("replace") : t("add")}
          <input
            id={inputId}
            type="file"
            accept="image/jpeg,image/png"
            className="sr-only"
            disabled={pending}
            onChange={(e) => {
              upload(e.currentTarget.files);
              e.currentTarget.value = "";
            }}
          />
        </label>
        {picture && (
          <Button onClick={() => act(() => remove(locale, mailingId))} disabled={pending}>
            {t("remove")}
          </Button>
        )}
      </div>
      <p className="mt-2 text-[12.5px]" aria-live="polite">
        {problem ? <span className="text-bad">{t(`errors.${problem}`)}</span> : <span className="text-muted">{t("rules")}</span>}
      </p>

      {picture && (
        <div className="mt-5 flex flex-col gap-3 border-t border-line pt-4">
          {(["en", "fr"] as const).map((l) => (
            <Field key={l} label={t(`alt.${l}`)} hint={t("altHint")} error={altBad(l) ? t("altTooLong") : undefined}>
              {(p) => (
                <Input
                  {...p}
                  lang={l}
                  value={alt[l]}
                  maxLength={PICTURE_ALT_MAX}
                  disabled={pending}
                  onChange={(e) => {
                    const value = e.currentTarget.value;
                    setAltSaved(false);
                    setAlt((a) => ({ ...a, [l]: value }));
                  }}
                />
              )}
            </Field>
          ))}
          <div className="flex items-center gap-3">
            <Button onClick={saveAlt} disabled={pending || !altChanged || altBad("en") || altBad("fr")}>
              {t("saveAlt")}
            </Button>
            <span className="text-[12.5px] text-muted" aria-live="polite">
              {altSaved && !altChanged ? t("altSaved") : null}
            </span>
          </div>
        </div>
      )}
    </Card>
  );
}
