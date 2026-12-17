"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, useTransition, type FormEvent } from "react";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { useRouter } from "@/i18n/navigation";
import { errorText } from "@/lib/actions/errors";
import type { ActionResult } from "@/lib/actions/result";
import { isOfficeExport, MAX_IMPORT_BYTES } from "@/lib/imports/mapping";

type UploadProblem = "empty" | "too_large" | "office_export";
type Upload = (locale: string, form: FormData) => Promise<ActionResult<{ id: string }> | { ok: false; error: "file"; problem: UploadProblem }>;

/**
 * Step 1: choose a CSV file, or Mailchimp's export (decision 0092). Size
 * and an office's export marker are checked here first, so a wrong file
 * is turned away before it is sent; inside a ZIP, the API checks.
 */
export function UploadImport({ upload, campaign, mailchimp = false }: { upload: Upload; campaign: boolean; mailchimp?: boolean }) {
  const t = useTranslations("App.imports");
  const te = useTranslations("App.errors");
  const locale = useLocale();
  const router = useRouter();
  const [problem, setProblem] = useState<UploadProblem | "rejected" | null>(null);
  const [pending, start] = useTransition();

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    const file = form.get("file");
    if (!(file instanceof File) || file.size === 0) return setProblem("empty");
    if (file.size > MAX_IMPORT_BYTES) return setProblem("too_large");
    start(async () => {
      if (campaign && !file.name.toLowerCase().endsWith(".zip") && isOfficeExport(await file.slice(0, 64).text())) return setProblem("office_export");
      setProblem(null);
      const result = await upload(locale, form);
      if (result.ok) {
        router.push(`/app/contacts/import/${result.data.id}`);
        return;
      }
      if (result.error === "file") setProblem(result.problem);
      else if (result.error === "validation_failed") setProblem("rejected");
      else toast.error(errorText(te, result.error));
    });
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-4 text-[15px]">
      <ul className="list-disc pl-5 leading-[1.6] text-muted">
        {mailchimp ? (
          <>
            <li>{t("mailchimp.ruleExport")}</li>
            <li>{t("mailchimp.ruleConsent")}</li>
            <li>{t("mailchimp.ruleKnown")}</li>
            <li>{t("mailchimp.ruleLeftOut")}</li>
          </>
        ) : (
          <>
            <li>{t("ruleHeader")}</li>
            <li>{t("ruleSize")}</li>
            <li>{t("ruleFormat")}</li>
            <li>{t("ruleConsent")}</li>
          </>
        )}
      </ul>
      <label className="flex flex-col gap-1.5">
        <span className="text-[14.5px] font-medium text-ink/80">{mailchimp ? t("mailchimp.file") : t("file")}</span>
        <input
          type="file"
          name="file"
          accept={mailchimp ? ".zip,.csv,application/zip,text/csv" : ".csv,text/csv"}
          required
          aria-describedby={problem ? `upload-problem${mailchimp ? "-mailchimp" : ""}` : undefined}
          aria-invalid={problem ? true : undefined}
          onChange={() => setProblem(null)}
          className="block w-full text-[14.5px] file:mr-3 file:h-9 file:cursor-pointer file:rounded-lg file:border-0 file:bg-panel file:px-3.5 file:text-[14.5px] file:font-medium file:ring-1 file:ring-line"
        />
      </label>
      {problem && (
        <p id={`upload-problem${mailchimp ? "-mailchimp" : ""}`} role="alert" className="text-[14.5px] text-bad">
          {t(`problems.${problem}`)}
        </p>
      )}
      <div>
        <Button type="submit" variant="primary" pending={pending}>
          {t("upload")}
        </Button>
      </div>
    </form>
  );
}
