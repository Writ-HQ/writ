"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useEffect, useState } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { components } from "@/lib/api/schema.gen";
import { factsToCheck, readStep } from "@/lib/cases/agent";

type Suggestion = components["schemas"]["Suggestion"];
type Agent = components["schemas"]["CaseAgent"];
type Edits = { subject?: string; text?: string; note?: string };

const WAIT_MS = 120_000;
const EVERY_MS = 3000;
const SHOWN = 5;

/**
 * The case agent on a case (decision 0098): whether it works the case,
 * the one step it proposes, written by AI and marked so, to change and
 * approve or dismiss, and the steps decided before. Give it the newest
 * step's id as its key, so edits start again with a new step.
 */
export function CaseAgent({
  caseId,
  agent,
  steps,
  canWrite,
  closed,
  timeZone,
  set,
  approve,
  dismiss,
}: {
  caseId: string;
  agent: Agent | null;
  steps: Suggestion[];
  canWrite: boolean;
  closed: boolean;
  timeZone: string;
  set: (locale: string, caseId: string, state: "active" | "paused" | "stopped") => Promise<ActionResult>;
  approve: (locale: string, suggestionId: string, edits: Edits) => Promise<ActionResult>;
  dismiss: (locale: string, suggestionId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.case.agent");
  const locale = useLocale();
  const format = useFormatter();
  const router = useRouter();
  const setting = useAction(set);
  const approving = useAction(approve);
  const dismissing = useAction(dismiss);
  const pending = steps.find((s) => s.status === "pending") ?? null;
  const step = pending ? readStep(pending) : null;
  const [subject, setSubject] = useState(step?.email?.subject ?? "");
  const [text, setText] = useState(step?.email?.text ?? "");
  const [note, setNote] = useState(step?.note ?? "");
  const [startedAt, setStartedAt] = useState<number | null>(null);
  const [checking, setChecking] = useState(false);
  const [slow, setSlow] = useState(false);
  const state = agent?.state ?? "off";
  const lastRun = agent?.last_run_at ? Date.parse(agent.last_run_at) : 0;
  const thinking = startedAt !== null && lastRun < startedAt && !pending;

  useEffect(() => {
    if (!thinking) return;
    const timer = setInterval(() => router.refresh(), EVERY_MS);
    const late = setTimeout(() => setSlow(true), WAIT_MS);
    return () => {
      clearInterval(timer);
      clearTimeout(late);
    };
  }, [thinking, router]);

  const change = async (to: "active" | "paused" | "stopped") => {
    setSlow(false);
    const at = Date.now();
    const result = await setting.run([locale, caseId, to], undefined, {
      assistant_off: t("off"),
      provider_not_configured: t("notConfigured"),
      validation_failed: t("closedCase"),
    });
    if (result.ok && to === "active") setStartedAt(at);
  };
  const doIt = async () => {
    if (!pending || !step) return;
    const edits: Edits = {};
    if (step.email) {
      if (subject.trim() !== step.email.subject) edits.subject = subject;
      if (text.trim() !== step.email.text) edits.text = text;
    } else if (!step.consent && note.trim() !== (step.note ?? "")) {
      edits.note = note;
    }
    await approving.run([locale, pending.id, edits], step.email ? t("sent") : step.consent ? t("consentRecorded") : t("done"), {
      mailbox_required: t("mailboxRequired"),
      mailbox_needs_reconnect: t("mailboxReconnect"),
      validation_failed: t("refused"),
      conflict: t("stale"),
      provider_not_configured: t("noMail"),
    });
    setChecking(false);
  };
  // A day without a time, the same in every time zone.
  const plainDay = (d: string) => format.dateTime(new Date(`${d}T00:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
  const day = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeZone });
  const facts = step?.email ? factsToCheck(text) : [];
  const decided = steps.filter((s) => s.status !== "pending").slice(0, SHOWN);

  return (
    <div className="flex flex-col gap-4">
      <p className="text-[15px] text-muted">{t(`state.${state}`)}</p>
      {state === "active" && agent?.next_check_at && !pending && (
        <p className="text-[15px]">{t("waiting", { day: day(agent.next_check_at), reason: agent.wait_reason })}</p>
      )}
      {state === "active" && (agent?.last_outcome === "over_allowance" || agent?.last_outcome === "failed") && !pending && (
        <p className="text-[15px]">{t(`outcome.${agent.last_outcome}`)}</p>
      )}
      {thinking && <p className="text-[14.5px] text-muted">{slow ? t("slow") : t("reading")}</p>}

      {canWrite && (
        <div className="flex flex-wrap gap-2">
          {(state === "off" || state === "stopped") && !closed && (
            <Button variant="secondary" onClick={() => void change("active")} disabled={setting.pending}>
              {t("start")}
            </Button>
          )}
          {state === "paused" && (
            <Button variant="secondary" onClick={() => void change("active")} disabled={setting.pending}>
              {t("resume")}
            </Button>
          )}
          {state === "active" && !pending && (
            <Button variant="secondary" onClick={() => void change("active")} disabled={setting.pending || thinking}>
              {t("lookNow")}
            </Button>
          )}
          {state === "active" && (
            <Button variant="ghost" onClick={() => void change("paused")} disabled={setting.pending}>
              {t("pause")}
            </Button>
          )}
          {(state === "active" || state === "paused") && (
            <Button variant="ghost" onClick={() => void change("stopped")} disabled={setting.pending}>
              {t("stop")}
            </Button>
          )}
        </div>
      )}

      {pending && step && (
        <section aria-label={t("proposed")} className="rounded-xl bg-panel p-4">
          <p className="text-[13px] font-medium uppercase tracking-wide text-muted">{t("byAI")}</p>
          <h3 className="mt-2 text-[15.5px] font-medium">{t(`steps.${step.step}`)}</h3>
          <p className="mt-1 text-[14.5px] text-muted">{t("why", { reason: step.reason })}</p>
          {step.email ? (
            <div className="mt-3 flex flex-col gap-2">
              <p className="text-[14px] text-muted">
                {step.email.agency ? t("toAgency", { name: step.email.agency, address: step.email.to }) : t("toPerson", { address: step.email.to })}
                {" · "}
                {t(`language.${step.email.language}`)}
              </p>
              <label className="flex flex-col gap-1 text-[14px]">
                <span className="text-muted">{t("subject")}</span>
                <input
                  value={subject}
                  maxLength={200}
                  disabled={!canWrite}
                  onChange={(e) => setSubject(e.target.value)}
                  className="rounded-lg border border-line bg-white px-3 py-2 text-[15px]"
                />
              </label>
              <label className="flex flex-col gap-1 text-[14px]">
                <span className="text-muted">{t("text")}</span>
                <textarea
                  value={text}
                  maxLength={4000}
                  rows={8}
                  disabled={!canWrite}
                  onChange={(e) => setText(e.target.value)}
                  className="rounded-lg border border-line bg-white px-3 py-2 text-[15px] leading-[1.55]"
                />
              </label>
              <p className="text-[13px] text-muted">{t("fromYours")}</p>
            </div>
          ) : step.consent ? (
            <div className="mt-3 flex flex-col gap-2">
              <p className="text-[14px] text-muted">{t("theirWords", { day: plainDay(step.consent.received_on) })}</p>
              <blockquote className="rounded-lg border border-line bg-white px-3 py-2 text-[15px] leading-[1.55]">{step.consent.quote}</blockquote>
              <p className="text-[13px] text-muted">{t("consentHint")}</p>
            </div>
          ) : (
            <div className="mt-3 flex flex-col gap-2">
              <label className="flex flex-col gap-1 text-[14px]">
                <span className="text-muted">{step.step === "close_case" ? t("closing") : t("note")}</span>
                <textarea
                  value={note}
                  maxLength={2000}
                  rows={4}
                  disabled={!canWrite}
                  onChange={(e) => setNote(e.target.value)}
                  className="rounded-lg border border-line bg-white px-3 py-2 text-[15px] leading-[1.55]"
                />
              </label>
              {(step.status || step.due_on) && (
                <p className="text-[14px] text-muted">
                  {[step.status && t("setStatus", { status: t(`status.${step.status}`) }), step.due_on && t("setDue", { day: step.due_on })]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              )}
            </div>
          )}
          {canWrite && (
            <div className="mt-4 flex flex-wrap justify-end gap-2">
              <Button variant="ghost" onClick={() => void dismissing.run([locale, pending.id])} disabled={dismissing.pending}>
                {t("dismiss")}
              </Button>
              <Button
                variant="primary"
                onClick={() => (step.email ? setChecking(true) : void doIt())}
                disabled={approving.pending || (step.email ? !subject.trim() || !text.trim() : !step.consent && !note.trim())}
              >
                {step.email ? t("review") : step.consent ? t("recordConsent") : step.step === "close_case" ? t("close") : t("approve")}
              </Button>
            </div>
          )}
          {step.email && (
            <Dialog
              open={checking}
              onOpenChange={(o) => !approving.pending && setChecking(o)}
              title={t("check.title")}
              description={step.email.agency ? t("toAgency", { name: step.email.agency, address: step.email.to }) : t("toPerson", { address: step.email.to })}
            >
              <div className="text-[15px] leading-[1.55]">
                <p>{facts.length > 0 ? t("check.facts") : t("check.none")}</p>
                {facts.length > 0 && (
                  <ul className="mt-2 flex max-h-60 list-disc flex-col gap-1 overflow-y-auto pl-5">
                    {facts.map((f) => (
                      <li key={f}>{f}</li>
                    ))}
                  </ul>
                )}
              </div>
              <div className="mt-6 flex justify-end gap-2">
                <Button onClick={() => setChecking(false)} disabled={approving.pending}>
                  {t("check.back")}
                </Button>
                <Button variant="primary" pending={approving.pending} onClick={() => void doIt()}>
                  {t("send")}
                </Button>
              </div>
            </Dialog>
          )}
        </section>
      )}

      {decided.length > 0 && (
        <div>
          <h3 className="text-[14px] text-muted">{t("before")}</h3>
          <ul className="mt-1 flex flex-col gap-1 text-[14.5px]">
            {decided.map((s) => {
              const b = readStep(s);
              return (
                <li key={s.id}>
                  {b ? t(`steps.${b.step}`) : t("unknown")} · {t(`decided.${s.status}`)}
                  {s.decided_at && ` · ${day(s.decided_at)}`}
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </div>
  );
}
