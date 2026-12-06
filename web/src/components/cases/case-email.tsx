"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Input } from "@/components/app/field";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { sizeParts } from "@/lib/cases/documents";
import { keptCount, parseCaseNumber, type CaseEmail, type CaseEmailDetail } from "@/lib/cases/email";

// Email forwarded to cases (decision 0037): the forwarding address, the
// list of forwarded email, and filing or deleting one.

/** The tenant's forwarding address, to copy, and a new one for owners and admins. */
export function MailboxAddress({
  address,
  canRotate,
  rotate,
}: {
  address: string;
  canRotate: boolean;
  rotate: (locale: string) => Promise<ActionResult<{ address: string }>>;
}) {
  const t = useTranslations("App.caseEmail");
  const locale = useLocale();
  const [copied, setCopied] = useState(false);
  const action = useAction(rotate);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(address);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap gap-2">
        <Input readOnly value={address} aria-label={t("address")} onFocus={(e) => e.currentTarget.select()} className="min-w-0 flex-1 font-mono text-[12.5px]" />
        <Button onClick={copy} aria-live="polite">
          {copied ? t("copied") : t("copy")}
        </Button>
        {canRotate && (
          <ConfirmButton
            size="md"
            variant="ghost"
            title={t("rotateTitle")}
            description={t("rotateBody")}
            confirmLabel={t("rotate")}
            danger
            onConfirm={async () => (await action.run([locale], t("rotated"))).ok}
          >
            {t("rotate")}
          </ConfirmButton>
        )}
      </div>
      <p className="text-[12.5px] leading-[1.55] text-muted">{t("private")}</p>
    </div>
  );
}

/** Forwarded email, newest first, each linking to its page. */
export function EmailList({ emails, showCase }: { emails: CaseEmail[] | null; showCase: boolean }) {
  const t = useTranslations("App.caseEmail");
  const format = useFormatter();
  if (emails === null) return <p className="text-[13.5px] text-muted">{t("listError")}</p>;
  if (emails.length === 0) return <p className="text-[13.5px] text-muted">{showCase ? t("noneWaiting") : t("noneOnCase")}</p>;
  return (
    <ul className="flex flex-col divide-y divide-line text-[13.5px]">
      {emails.map((e) => {
        const kept = keptCount(e);
        return (
          <li key={e.id} className="py-2.5 first:pt-0 last:pb-0">
            <Link href={`/app/casework/email/${e.id}`} className="font-medium break-words text-ink underline-offset-2 hover:underline">
              {e.subject || t("noSubject")}
            </Link>
            <p className="text-[12px] text-muted">
              {t("forwardedBy", { name: e.forwarded_by?.display_name || t("formerMember") })}
              {" · "}
              {format.dateTime(new Date(e.received_at), { dateStyle: "medium", timeStyle: "short" })}
              {kept > 0 && ` · ${t("documents", { count: kept })}`}
              {showCase && e.case && ` · #${e.case.number}`}
            </p>
          </li>
        );
      })}
    </ul>
  );
}

/** One email's attachments: those kept as documents, and those that are not. */
export function Attachments({ email }: { email: CaseEmailDetail }) {
  const t = useTranslations("App.caseEmail");
  const td = useTranslations("App.case.documents");
  if (email.attachments.length === 0) return <p className="text-[13.5px] text-muted">{t("noAttachments")}</p>;
  return (
    <ul className="flex flex-col gap-1.5 text-[13.5px]">
      {email.attachments.map((a, i) => {
        const size = sizeParts(a.byte_size);
        return (
          <li key={i}>
            <span className={a.kept ? "font-medium text-ink" : "text-ink/60"}>{a.name}</span>
            <span className="text-[12px] text-muted">
              {" · "}
              {td(size.unit, { value: size.value })}
              {" · "}
              {a.kept ? (email.case ? t("keptFiled") : t("keptWaiting")) : t("notKept")}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

/** Files an email waiting to be filed on the case with the number typed. */
export function FileEmail({ emailId, file }: { emailId: string; file: (locale: string, emailId: string, caseNumber: number) => Promise<ActionResult<{ caseId: string }>> }) {
  const t = useTranslations("App.caseEmail");
  const locale = useLocale();
  const router = useRouter();
  const inputId = useId();
  const [value, setValue] = useState("");
  const [invalid, setInvalid] = useState(false);
  const action = useAction(file);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const n = parseCaseNumber(value);
    setInvalid(n === null);
    if (n === null) return;
    const result = await action.run([locale, emailId, n], t("filed", { number: n }));
    if (result.ok && result.data.caseId) router.push(`/app/casework/${result.data.caseId}`);
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-1.5" noValidate>
      <label htmlFor={inputId} className="text-[13px] font-medium text-ink/80">
        {t("fileLabel")}
      </label>
      <div className="flex gap-2">
        <Input id={inputId} inputMode="numeric" value={value} onChange={(e) => setValue(e.target.value)} placeholder="12" className="w-32" aria-invalid={invalid} />
        <Button type="submit" variant="primary" pending={action.pending}>
          {t("file")}
        </Button>
      </div>
      <p className="text-[12.5px] text-muted" aria-live="polite">
        {invalid ? <span className="text-bad">{t("fileInvalid")}</span> : t("fileHint")}
      </p>
    </form>
  );
}

/** Deletes an email, for owners and admins; documents made from it stay. */
export function DeleteEmail({ emailId, remove }: { emailId: string; remove: (locale: string, emailId: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.caseEmail");
  const locale = useLocale();
  const router = useRouter();
  const action = useAction(remove);
  return (
    <ConfirmButton
      variant="danger-ghost"
      title={t("deleteTitle")}
      description={t("deleteBody")}
      confirmLabel={t("delete")}
      danger
      onConfirm={async () => {
        const ok = (await action.run([locale, emailId], t("deleted"))).ok;
        if (ok) router.push("/app/casework/email");
        return ok;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
