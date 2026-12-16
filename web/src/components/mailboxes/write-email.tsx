"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { Button, buttonStyles } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { MAX_EMAIL_TEXT, validSubject, type EmailValues, type MailboxReadiness } from "@/lib/mailboxes/emails";

type Sent = { status: "queued" | "waiting" | "sending" | "sent" | "failed"; sendAfter: string | null };
type Send = (locale: string, personId: string, values: EmailValues) => Promise<ActionResult<Sent>>;

const schema = z.object({
  to: z.string().min(1),
  subject: z.string().refine(validSubject),
  text: z
    .string()
    .max(MAX_EMAIL_TEXT)
    .refine((s) => s.trim() !== ""),
});
type FormValues = z.infer<typeof schema>;

/**
 * "Write an email": to one of the person's addresses, from the writer's
 * own mailbox (decision 0086), never from Writ's. Without a working
 * mailbox it says why and where to connect one.
 */
export function WriteEmail({
  personId,
  addresses,
  caseId,
  readiness,
  optedOut,
  timeZone,
  send,
}: {
  personId: string;
  addresses: string[];
  caseId?: string;
  readiness: MailboxReadiness;
  /** Whether the person has opted out of email: warned, not refused. */
  optedOut: boolean;
  timeZone: string;
  send: Send;
}) {
  const t = useTranslations("App.writeEmail");
  const [open, setOpen] = useState(false);
  if (readiness === "unavailable") return null;
  return (
    <>
      <Button onClick={() => setOpen(true)}>{t("button")}</Button>
      <Dialog open={open} onOpenChange={setOpen} title={t("title")} description={readiness === "working" ? t("description") : undefined}>
        {readiness !== "working" ? (
          <div className="flex flex-col gap-4">
            <p className="text-[15px] text-ink/80">{readiness === "none" ? t("noMailbox") : t("needsReconnect")}</p>
            <div className="flex justify-end">
              <Link href="/app/settings/email" className={buttonStyles({ variant: "primary" })}>
                {readiness === "none" ? t("connect") : t("reconnect")}
              </Link>
            </div>
          </div>
        ) : addresses.length === 0 ? (
          <p className="text-[15px] text-ink/80">{t("noAddress")}</p>
        ) : (
          <EmailForm personId={personId} addresses={addresses} caseId={caseId} optedOut={optedOut} timeZone={timeZone} send={send} onSent={() => setOpen(false)} />
        )}
      </Dialog>
    </>
  );
}

function EmailForm({
  personId,
  addresses,
  caseId,
  optedOut,
  timeZone,
  send,
  onSent,
}: {
  personId: string;
  addresses: string[];
  caseId?: string;
  optedOut: boolean;
  timeZone: string;
  send: Send;
  onSent: () => void;
}) {
  const t = useTranslations("App.writeEmail");
  const locale = useLocale();
  const format = useFormatter();
  const { run, pending } = useAction(send);
  const form = useForm<FormValues>({ resolver: zodResolver(schema), defaultValues: { to: addresses[0], subject: "", text: "" } });
  const submit = form.handleSubmit(async (values) => {
    const result = await run([locale, personId, { ...values, ...(caseId ? { caseId } : {}) }], undefined, {
      mailbox_required: t("noMailbox"),
      mailbox_needs_reconnect: t("needsReconnect"),
      provider_not_configured: t("notConfigured"),
    });
    if (result.ok) {
      if (result.data.status === "waiting" && result.data.sendAfter) {
        const when = format.dateTime(new Date(result.data.sendAfter), { dateStyle: "medium", timeStyle: "short", timeZone });
        toast.success(t("waiting", { when }));
      } else {
        toast.success(t("queued"));
      }
      form.reset({ to: addresses[0], subject: "", text: "" });
      onSent();
      return;
    }
    if (result.fields?.to) form.setError("to", { message: t("invalidTo") });
    if (result.fields?.subject) form.setError("subject", { message: t("invalidSubject") });
    if (result.fields?.text) form.setError("text", { message: t("invalidText") });
  });
  const errors = form.formState.errors;
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {optedOut && (
        <p role="note" className="rounded-[14px] bg-warning/10 p-3 text-[14.5px] text-ink/80 ring-1 ring-warning/30">
          {t("optedOut")}
        </p>
      )}
      <Field label={t("to")} error={errors.to ? t("invalidTo") : undefined}>
        {(ids) => (
          <Select {...ids} {...form.register("to")}>
            {addresses.map((a) => (
              <option key={a} value={a}>
                {a}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t("subject")} error={errors.subject ? t("invalidSubject") : undefined}>
        {(ids) => <Input autoComplete="off" maxLength={200} {...ids} {...form.register("subject")} />}
      </Field>
      <Field label={t("text")} hint={t("textHint")} error={errors.text ? t("invalidText") : undefined}>
        {(ids) => <Textarea rows={9} maxLength={MAX_EMAIL_TEXT} {...ids} {...form.register("text")} />}
      </Field>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("send")}
        </Button>
      </div>
    </form>
  );
}

type Pending = {
  id: string;
  to: string;
  subject: string;
  status: "queued" | "waiting" | "sending" | "sent" | "failed";
  failure: string | null;
  send_after: string | null;
  created_at: string;
};

/** The writer's emails to this person that have not gone, with why. */
export function PendingEmails({ emails, timeZone }: { emails: Pending[]; timeZone: string }) {
  const t = useTranslations("App.writeEmail");
  const format = useFormatter();
  if (emails.length === 0) return null;
  return (
    <div className="mt-4 border-t border-line/70 pt-3">
      <p className="text-[14px] font-medium text-ink/80">{t("pendingTitle")}</p>
      <ul className="mt-2 flex flex-col gap-2 text-[14.5px]">
        {emails.map((e) => (
          <li key={e.id} className="flex flex-col">
            <span className="truncate">{e.subject}</span>
            <span className={e.status === "failed" ? "text-bad" : "text-muted"}>
              {e.status === "failed"
                ? t(`failures.${e.failure ?? "failed"}` as Parameters<typeof t>[0])
                : e.status === "waiting" && e.send_after
                  ? t("statusWaiting", { when: format.dateTime(new Date(e.send_after), { dateStyle: "medium", timeStyle: "short", timeZone }) })
                  : t("statusQueued")}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
