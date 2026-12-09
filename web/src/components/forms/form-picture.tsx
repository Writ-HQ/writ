"use client";

import { useLocale, useTranslations } from "next-intl";
import { useId, useState, useTransition } from "react";

import { Button } from "@/components/app/button";
import { Card } from "@/components/dashboard/kit";
import type { ActionResult } from "@/lib/actions/result";
import { pictureLink } from "@/lib/forms/forms";

type Problem = "empty" | "too_large" | "not_picture" | "failed";

/**
 * A form's picture, shown at the top of its page (decision 0045): add one,
 * replace it or take it away. Its description in each language is with the
 * form's text. A closed form's picture is not public, so it is not shown
 * here either; its size is.
 */
export function FormPicture({
  formId,
  formKey,
  open,
  picture,
  set,
  remove,
}: {
  formId: string;
  formKey: string;
  open: boolean;
  picture: { id: string; width: number; height: number } | null;
  set: (locale: string, formId: string, form: FormData) => Promise<ActionResult | { ok: false; error: "file"; problem: Exclude<Problem, "failed"> }>;
  remove: (locale: string, formId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.forms.picture");
  const locale = useLocale();
  const inputId = useId();
  const [pending, start] = useTransition();
  const [problem, setProblem] = useState<Problem | null>(null);
  const src = picture && open ? pictureLink(process.env.NEXT_PUBLIC_API_URL ?? "", formKey, picture.id) : null;

  const upload = (files: FileList | null) => {
    const file = files?.[0];
    if (!file) return;
    setProblem(null);
    start(async () => {
      const form = new FormData();
      form.set("file", file);
      try {
        const got = await set(locale, formId, form);
        if (!got.ok) setProblem(got.error === "file" && "problem" in got ? got.problem : got.error === "validation_failed" ? "not_picture" : "failed");
      } catch {
        setProblem("failed");
      }
    });
  };
  const takeAway = () => {
    setProblem(null);
    start(async () => {
      try {
        const got = await remove(locale, formId);
        if (!got.ok) setProblem("failed");
      } catch {
        setProblem("failed");
      }
    });
  };

  return (
    <Card title={t("title")} hint={t("hint")}>
      {picture ? (
        <div className="flex flex-wrap items-center gap-4">
          {src ? (
            // eslint-disable-next-line @next/next/no-img-element -- served by the API, not this app
            <img src={src} alt="" width={picture.width} height={picture.height} className="h-24 w-auto rounded-lg object-cover ring-1 ring-line" />
          ) : (
            <span className="flex h-24 w-36 items-center justify-center rounded-lg bg-panel px-3 text-center text-[12.5px] text-muted">{t("closedPreview")}</span>
          )}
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
          <Button onClick={takeAway} disabled={pending}>
            {t("remove")}
          </Button>
        )}
      </div>
      <p className="mt-2 text-[12.5px]" aria-live="polite">
        {problem ? <span className="text-bad">{t(`errors.${problem}`)}</span> : <span className="text-muted">{t("rules")}</span>}
      </p>
    </Card>
  );
}
