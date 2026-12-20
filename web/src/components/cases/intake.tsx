"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useState } from "react";

import { Button } from "@/components/app/button";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { components } from "@/lib/api/schema.gen";
import { canApprove, personName, readIntake } from "@/lib/cases/intake";
import { arrived } from "@/lib/email/compliance";

type Suggestion = components["schemas"]["Suggestion"];

const WAIT_MS = 120_000;
const EVERY_MS = 3000;

/**
 * The intake assistant on an email waiting to be filed (decision 0096):
 * who wrote it, which case it belongs to (or a new one) and a reply to
 * send. Written by AI and marked so; nothing happens until someone on the
 * team approves it, and the reply is theirs to send. Give it the newest
 * suggestion's id as its key, so an edited summary starts again with it.
 */
export function Intake({
  emailId,
  latest,
  ask,
  approve,
  dismiss,
}: {
  emailId: string;
  latest: Suggestion | null;
  ask: (locale: string, emailId: string) => Promise<ActionResult<string>>;
  approve: (locale: string, suggestionId: string, summary: string) => Promise<ActionResult<{ caseId: string }>>;
  dismiss: (locale: string, suggestionId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.caseEmail.intake");
  const locale = useLocale();
  const router = useRouter();
  const asking = useAction(ask);
  const approving = useAction(approve);
  const dismissing = useAction(dismiss);
  const [askedAt, setAskedAt] = useState<string | null>(null);
  const [slow, setSlow] = useState(false);
  const [copied, setCopied] = useState(false);
  const pending = latest && latest.status === "pending" ? latest : null;
  const body = pending ? readIntake(pending) : null;
  const drafted = body?.case?.new?.summary ?? "";
  const [summary, setSummary] = useState(drafted);
  const waiting = !arrived(latest, askedAt);

  useEffect(() => {
    if (!waiting || !askedAt) return;
    const timer = setInterval(() => router.refresh(), EVERY_MS);
    const late = setTimeout(() => setSlow(true), WAIT_MS);
    return () => {
      clearInterval(timer);
      clearTimeout(late);
    };
  }, [waiting, askedAt, router]);

  const start = async () => {
    setSlow(false);
    const result = await asking.run([locale, emailId], undefined, { assistant_off: t("off"), provider_not_configured: t("notConfigured") });
    if (result.ok) setAskedAt(result.data);
  };
  const doIt = async () => {
    if (!pending) return;
    const edited = body?.case?.new && summary.trim() !== drafted ? summary : "";
    const result = await approving.run([locale, pending.id, edited], t("done"), { validation_failed: t("refused"), conflict: t("stale") });
    if (result.ok) router.push(`/app/casework/${result.data.caseId}`);
  };
  const copy = async () => {
    if (!body?.reply) return;
    await navigator.clipboard.writeText(body.reply.text);
    setCopied(true);
  };

  if (!body) {
    return (
      <div className="flex flex-col gap-3">
        <p className="text-[15px] text-muted">{t("what")}</p>
        <div>
          <Button variant="secondary" onClick={() => void start()} disabled={asking.pending || waiting}>
            {waiting ? t("reading") : t("ask")}
          </Button>
        </div>
        {waiting && slow && <p className="text-[14.5px] text-muted">{t("slow")}</p>}
      </div>
    );
  }

  const p = body.person;
  const c = body.case;
  return (
    <section aria-label={t("proposal")} className="flex flex-col gap-3">
      <p className="text-[13px] font-medium uppercase tracking-wide text-muted">{t("byAI")}</p>
      {body.outcome !== "proposed" && <p className="text-[15px]">{t(`outcome.${body.outcome}`)}</p>}
      {body.outcome === "proposed" && !body.casework && <p className="text-[15px]">{t("notCasework", { reason: body.reason ?? "" })}</p>}

      {p && (
        <div>
          <p className="text-[13px] text-muted">{t("person")}</p>
          {p.id ? (
            <Link href={`/app/contacts/${p.id}`} className="text-[15px] font-medium underline-offset-2 hover:underline">
              {personName(body)}
            </Link>
          ) : (
            <p className="text-[15px]">
              {t("newPerson", { name: personName(body) })}
              {p.new?.email && <span className="text-muted"> · {p.new.email}</span>}
              {p.new?.phone && <span className="text-muted"> · {p.new.phone}</span>}
            </p>
          )}
        </div>
      )}

      {c && (
        <div>
          <p className="text-[13px] text-muted">{t("case")}</p>
          {c.id ? (
            <p className="text-[15px]">
              <Link href={`/app/casework/${c.id}`} className="font-medium underline-offset-2 hover:underline">
                {t("existingCase", { number: c.number ?? 0 })}
              </Link>
              {c.summary && <span className="text-muted"> · {c.summary}</span>}
            </p>
          ) : (
            <div className="flex flex-col gap-2">
              <p className="text-[15px]">{t("newCase")}</p>
              <label className="flex flex-col gap-1 text-[14px]">
                <span className="text-muted">{t("summary")}</span>
                <input
                  value={summary}
                  maxLength={200}
                  onChange={(e) => setSummary(e.target.value)}
                  className="rounded-lg border border-line bg-white px-3 py-2 text-[15px]"
                />
              </label>
              <p className="text-[14px] text-muted">
                {[c.new?.topic && t("topic", { name: c.new.topic }), c.new?.agency && t("agency", { name: c.new.agency }), c.new?.due_on && t("due", { day: c.new.due_on })]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            </div>
          )}
        </div>
      )}

      {body.reply && (
        <div>
          <p className="text-[13px] text-muted">{t("reply", { language: t(`language.${body.reply.language}`) })}</p>
          <div className="mt-1 rounded-lg bg-panel p-3 text-[14.5px] leading-[1.55] whitespace-pre-wrap">{body.reply.text}</div>
          <div className="mt-2">
            <Button variant="ghost" onClick={() => void copy()}>
              {copied ? t("copied") : t("copy")}
            </Button>
          </div>
          <p className="text-[13px] text-muted">{t("replyNote")}</p>
        </div>
      )}

      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={() => void dismissing.run([locale, pending!.id])} disabled={dismissing.pending}>
          {t("dismiss")}
        </Button>
        {canApprove(body) && (
          <Button variant="primary" onClick={() => void doIt()} disabled={approving.pending || (!!c?.new && summary.trim() === "")}>
            {c?.id ? t("approveFile", { number: c.number ?? 0 }) : t("approveOpen")}
          </Button>
        )}
      </div>
    </section>
  );
}
