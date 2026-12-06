"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useId, useState } from "react";

import { ConfirmButton } from "@/components/app/dialog";
import { RefreshWhile } from "@/components/app/refresh-while";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  anyScanning,
  canOpen,
  DOCUMENT_ACCEPT,
  documentProblem,
  nameFromFile,
  sizeParts,
  type CaseDocument,
  type DocumentProblem,
} from "@/lib/cases/documents";
import { cn } from "@/lib/cn";

type Upload = (locale: string, caseId: string, name: string, form: FormData) => Promise<ActionResult | { ok: false; error: "file"; problem: DocumentProblem }>;

/**
 * A case's documents (decision 0036): added by anyone who works on cases,
 * opened once the malware scan has passed, deleted by owners and admins.
 * While a scan runs, the page looks again every few seconds.
 */
export function CaseDocuments({
  caseId,
  documents,
  canWrite,
  canDelete,
  upload,
  remove,
}: {
  caseId: string;
  documents: CaseDocument[] | null;
  canWrite: boolean;
  canDelete: boolean;
  upload: Upload;
  remove: (locale: string, caseId: string, documentId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.case.documents");
  const format = useFormatter();
  const locale = useLocale();
  const inputId = useId();
  const add = useAction(upload as (locale: string, caseId: string, name: string, form: FormData) => Promise<ActionResult>);
  const del = useAction(remove);
  const [problem, setProblem] = useState<DocumentProblem | null>(null);

  const pick = async (file: File | undefined) => {
    if (!file) return;
    const head = new Uint8Array(await file.slice(0, 16).arrayBuffer());
    const p = documentProblem(file.size, head);
    setProblem(p);
    if (p) return;
    const form = new FormData();
    form.set("file", file);
    const result = (await add.run([locale, caseId, nameFromFile(file.name), form], t("added"))) as ActionResult | { ok: false; error: "file"; problem: DocumentProblem };
    if (!result.ok && result.error === "file" && "problem" in result) setProblem(result.problem);
  };

  const size = (bytes: number) => {
    const s = sizeParts(bytes);
    return t(s.unit, { value: format.number(s.value) });
  };

  return (
    <div className="flex flex-col gap-4 text-[13.5px]">
      <RefreshWhile active={anyScanning(documents)} everyMs={4000} />
      {documents === null ? (
        <p className="text-muted">{t("error")}</p>
      ) : documents.length === 0 ? (
        <p className="text-muted">{t("none")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {documents.map((d) => (
            <li key={d.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5 first:pt-0 last:pb-0">
              <div className="min-w-0 flex-1">
                {canOpen(d) ? (
                  <a
                    href={`/${locale}/app/casework/${caseId}/documents/${d.id}`}
                    className="font-medium break-words text-ink underline-offset-2 hover:underline"
                    rel="noreferrer"
                  >
                    {d.name}
                  </a>
                ) : (
                  <span className="font-medium break-words text-ink/70">{d.name}</span>
                )}
                <p className="text-[12px] text-muted">
                  {t(`kinds.${kindKey(d.content_type)}`)} · {size(d.byte_size)} · {d.uploaded_by?.display_name || t("formerMember")} ·{" "}
                  {format.dateTime(new Date(d.created_at), { dateStyle: "medium" })}
                </p>
                {d.scan_status !== "clean" && d.scan_status !== "unscanned" && (
                  <p className={cn("mt-0.5 text-[12px]", d.scan_status === "pending" ? "text-muted" : "text-bad")}>{t(`scan.${d.scan_status}`)}</p>
                )}
              </div>
              {canDelete && (
                <ConfirmButton
                  size="sm"
                  variant="danger-ghost"
                  title={t("deleteTitle")}
                  description={t("deleteBody", { name: d.name })}
                  confirmLabel={t("delete")}
                  danger
                  onConfirm={async () => (await del.run([locale, caseId, d.id], t("deleted"))).ok}
                >
                  {t("delete")}
                </ConfirmButton>
              )}
            </li>
          ))}
        </ul>
      )}
      {canWrite && (
        <div className="flex flex-col gap-1.5">
          <div>
            <label
              htmlFor={inputId}
              className={cn(
                "inline-flex cursor-pointer items-center rounded-lg px-3 py-2 text-[13.5px] font-medium ring-1 ring-line hover:bg-panel focus-within:ring-2 focus-within:ring-ink",
                add.pending && "cursor-wait opacity-60",
              )}
            >
              {add.pending ? t("uploading") : t("add")}
              <input
                id={inputId}
                type="file"
                accept={DOCUMENT_ACCEPT}
                disabled={add.pending}
                className="sr-only"
                onChange={(e) => {
                  void pick(e.target.files?.[0]);
                  e.target.value = "";
                }}
              />
            </label>
          </div>
          <p className="text-[12.5px] text-muted" aria-live="polite">
            {problem ? <span className="text-bad">{t(`problems.${problem}`)}</span> : t("hint")}
          </p>
        </div>
      )}
    </div>
  );
}

function kindKey(contentType: CaseDocument["content_type"]): "pdf" | "jpeg" | "png" | "heic" {
  switch (contentType) {
    case "application/pdf":
      return "pdf";
    case "image/jpeg":
      return "jpeg";
    case "image/png":
      return "png";
    default:
      return "heic";
  }
}
