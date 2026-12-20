"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useState } from "react";

import { Button } from "@/components/app/button";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { components } from "@/lib/api/schema.gen";
import { hasAIText, readBriefing, type BriefingTheme } from "@/lib/assist/briefing";
import { arrived } from "@/lib/email/compliance";

type Suggestion = components["schemas"]["Suggestion"];
type Edits = { headline: string; themes: BriefingTheme[]; solved: string[] };

const WAIT_MS = 120_000;
const EVERY_MS = 3000;

/**
 * This week's briefing (decision 0097): Writ's counts, and what the AI
 * wrote from the week's case summaries, which an owner or admin can change
 * or take out before sending it to the owners. Give it the suggestion's id
 * as its key, so edits start again with a new briefing.
 */
export function Briefing({
  latest,
  write,
  send,
  dismiss,
}: {
  latest: Suggestion | null;
  write: (locale: string) => Promise<ActionResult<string>>;
  send: (locale: string, suggestionId: string, edits: Edits) => Promise<ActionResult>;
  dismiss: (locale: string, suggestionId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.assistants.briefing");
  const locale = useLocale();
  const router = useRouter();
  const writing = useAction(write);
  const sending = useAction(send);
  const dismissing = useAction(dismiss);
  const [askedAt, setAskedAt] = useState<string | null>(null);
  const [slow, setSlow] = useState(false);
  const pending = latest && latest.status === "pending" ? latest : null;
  const body = pending ? readBriefing(pending) : null;
  const [headline, setHeadline] = useState(body?.headline ?? "");
  const [themes, setThemes] = useState<BriefingTheme[]>(body?.themes ?? []);
  const [solved, setSolved] = useState<string[]>(body?.solved ?? []);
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
    const result = await writing.run([locale], undefined, { assistant_off: t("off"), provider_not_configured: t("notConfigured") });
    if (result.ok) setAskedAt(result.data);
  };

  if (!body) {
    return (
      <div className="flex flex-col gap-3">
        <p className="max-w-2xl text-[15px] text-muted">{t("what")}</p>
        {latest?.status === "approved" && <p className="text-[15px]">{t("lastSent", { week: String(latest.body.week_of ?? "") })}</p>}
        <div>
          <Button variant="secondary" onClick={() => void start()} disabled={writing.pending || waiting}>
            {waiting ? t("writing") : t("write")}
          </Button>
        </div>
        {waiting && slow && <p className="text-[14.5px] text-muted">{t("slow")}</p>}
      </div>
    );
  }

  const c = body.counts;
  const solvedClean = solved.map((s) => s.trim()).filter(Boolean);
  return (
    <section aria-label={t("title")} className="flex flex-col gap-5">
      <p className="text-[15px] text-muted">{t("week", { week: body.week_of })}</p>
      {body.outcome !== "prepared" && <p className="text-[15px]">{t(`outcome.${body.outcome}`)}</p>}

      <div>
        <h3 className="text-[15px] font-medium">{t("counts")}</h3>
        <ul className="mt-2 flex flex-col gap-1 text-[15px]">
          <li>{t("opened", { now: c.opened, before: c.opened_last })}</li>
          <li>{t("closed", { now: c.closed, before: c.closed_last })}</li>
          <li>{t("openNow", { open: c.open, waiting: c.waiting, overdue: c.overdue })}</li>
          {body.topics.length > 0 && (
            <li>{t("topics", { list: body.topics.map((x) => `${x.topic || t("noTopic")} (${x.cases})`).join(", ") })}</li>
          )}
        </ul>
      </div>

      {(hasAIText(body) || body.outcome === "prepared") && (
        <div className="rounded-xl bg-panel p-4">
          <p className="text-[13px] font-medium uppercase tracking-wide text-muted">{t("byAI")}</p>
          <label className="mt-3 flex flex-col gap-1 text-[14px]">
            <span className="text-muted">{t("headline")}</span>
            <input value={headline} maxLength={200} onChange={(e) => setHeadline(e.target.value)} className="rounded-lg border border-line bg-white px-3 py-2 text-[15px]" />
          </label>
          <p className="mt-4 text-[14px] text-muted">{t("themes")}</p>
          {themes.length === 0 ? (
            <p className="text-[14.5px]">{t("none")}</p>
          ) : (
            <ul className="mt-1 flex flex-col gap-1">
              {themes.map((th, i) => (
                <li key={i} className="flex items-center justify-between gap-3 text-[15px]">
                  <span>
                    {th.theme} ({th.cases})
                  </span>
                  <Button variant="ghost" size="sm" onClick={() => setThemes(themes.filter((_, j) => j !== i))}>
                    {t("remove")}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <p className="mt-4 text-[14px] text-muted">{t("solved")}</p>
          {solved.length === 0 ? (
            <p className="text-[14.5px]">{t("none")}</p>
          ) : (
            <ul className="mt-1 flex flex-col gap-2">
              {solved.map((s, i) => (
                <li key={i} className="flex items-start gap-2">
                  <textarea
                    value={s}
                    maxLength={200}
                    rows={2}
                    aria-label={t("solvedItem", { n: i + 1 })}
                    onChange={(e) => setSolved(solved.map((x, j) => (j === i ? e.target.value : x)))}
                    className="flex-1 rounded-lg border border-line bg-white px-3 py-2 text-[15px]"
                  />
                  <Button variant="ghost" size="sm" onClick={() => setSolved(solved.filter((_, j) => j !== i))}>
                    {t("remove")}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <p className="mt-4 text-[13px] text-muted">{t("checkNames")}</p>
        </div>
      )}

      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" onClick={() => void dismissing.run([locale, pending!.id])} disabled={dismissing.pending}>
          {t("dismiss")}
        </Button>
        <Button
          variant="primary"
          onClick={() => void sending.run([locale, pending!.id, { headline: headline.trim(), themes, solved: solvedClean }], t("sent"), { provider_not_configured: t("noMail") })}
          disabled={sending.pending}
        >
          {t("send")}
        </Button>
      </div>
    </section>
  );
}
