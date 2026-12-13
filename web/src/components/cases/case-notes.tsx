"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Textarea } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { CaseNote } from "@/lib/cases/cases";

/** A case's notes, newest first, and adding one. Notes are kept as written: never edited or deleted. */
export function CaseNotes({ caseId, notes, canWrite, add }: { caseId: string; notes: CaseNote[] | null; canWrite: boolean; add: (locale: string, caseId: string, text: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.case");
  const format = useFormatter();
  const locale = useLocale();
  const { run, pending } = useAction(add);
  const [text, setText] = useState("");
  return (
    <div className="flex flex-col gap-4 text-[15px]">
      {canWrite && (
        <form
          className="flex flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (!text.trim()) return;
            void run([locale, caseId, text], t("noteAdded")).then((r) => r.ok && setText(""));
          }}
        >
          <Textarea value={text} onChange={(e) => setText(e.target.value)} maxLength={10_000} rows={3} placeholder={t("notePlaceholder")} aria-label={t("newNote")} />
          <p className="text-[13.5px] text-muted">{t("noteHint")}</p>
          <div>
            <Button type="submit" size="sm" variant="primary" pending={pending} disabled={!text.trim()}>
              {t("addNote")}
            </Button>
          </div>
        </form>
      )}
      {notes === null ? (
        <p className="text-muted">{t("notesError")}</p>
      ) : notes.length === 0 ? (
        <p className="text-muted">{t("noNotes")}</p>
      ) : (
        <ol className="flex flex-col gap-4">
          {notes.map((n) => (
            <li key={n.id}>
              <p className="text-[13.5px] text-muted">
                {n.author?.display_name || t("formerMember")} · {format.dateTime(new Date(n.created_at), { dateStyle: "medium", timeStyle: "short" })}
              </p>
              <p className="mt-1 leading-[1.55] whitespace-pre-wrap">{n.body}</p>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}
