"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useState } from "react";

import { Button } from "@/components/app/button";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { components } from "@/lib/api/schema.gen";
import { arrived, isOutdated, isRuleCheck, readCheck, type ComplianceFinding } from "@/lib/email/compliance";

type Suggestion = components["schemas"]["Suggestion"];

// How long to wait for a check before saying it is taking a while.
const WAIT_MS = 120_000;
const EVERY_MS = 3000;

/**
 * The compliance check on a draft (decision 0095): ask for it, wait while
 * the worker reads the draft, then show what it found. Written by AI and
 * marked so; it explains and never blocks sending.
 */
export function ComplianceCheck({
  mailingId,
  mailingUpdatedAt,
  latest,
  check,
  dismiss,
}: {
  mailingId: string;
  mailingUpdatedAt: string;
  latest: Suggestion | null;
  check: (locale: string, mailingId: string) => Promise<ActionResult<string>>;
  dismiss: (locale: string, suggestionId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.email.compliance");
  const locale = useLocale();
  const router = useRouter();
  const ask = useAction(check);
  const put = useAction(dismiss);
  const [askedAt, setAskedAt] = useState<string | null>(null);
  const [slow, setSlow] = useState(false);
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
    const result = await ask.run([locale, mailingId], undefined, {
      assistant_off: t("off"),
      provider_not_configured: t("notConfigured"),
    });
    if (result.ok) setAskedAt(result.data);
  };

  const body = latest && latest.status === "pending" ? readCheck(latest) : null;
  const ruleText = (check: ComplianceFinding["check"], language: ComplianceFinding["language"]) =>
    isRuleCheck(check) ? t(`rules.${check}`, { language: language ? t(`languageName.${language}`) : "" }) : null;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-xl text-[15px] text-muted">{t("what")}</p>
        <Button variant="secondary" onClick={() => void start()} disabled={ask.pending || waiting}>
          {waiting ? t("checking") : body ? t("again") : t("check")}
        </Button>
      </div>
      {waiting && slow && <p className="text-[14.5px] text-muted">{t("slow")}</p>}

      {body && (
        <section aria-label={t("result")} className="rounded-xl bg-panel p-4">
          <p className="text-[13px] font-medium uppercase tracking-wide text-muted">{t("byAI")}</p>
          {isOutdated(body, mailingUpdatedAt) && <p className="mt-2 text-[14.5px] text-ink">{t("outdated")}</p>}
          {body.outcome !== "checked" && <p className="mt-2 text-[14.5px] text-ink">{t(`outcome.${body.outcome}`)}</p>}
          {body.summary && <p className="mt-2 text-[15px]">{body.summary}</p>}
          {body.findings.length === 0 ? (
            <p className="mt-2 text-[15px]">{t("nothing")}</p>
          ) : (
            <ul className="mt-3 flex flex-col gap-3">
              {body.findings.map((f, i) => (
                <li key={i} className="rounded-lg bg-white p-3 ring-1 ring-line">
                  <p className="flex flex-wrap items-center gap-2 text-[14.5px]">
                    <span className={f.severity === "warning" ? "rounded-full bg-warning/10 px-2 py-0.5 font-medium text-warning" : "rounded-full bg-panel px-2 py-0.5 text-muted"}>
                      {t(`severity.${f.severity}`)}
                    </span>
                    <span className="font-medium">{t(`checks.${f.check}`)}</span>
                    {f.language && <span className="text-muted">{t(`language.${f.language}`)}</span>}
                  </p>
                  {f.excerpt && <blockquote className="mt-2 border-l-2 border-line pl-3 text-[14.5px] text-ink/80">{f.excerpt}</blockquote>}
                  <p className="mt-2 text-[14.5px]">
                    {ruleText(f.check, f.language) ?? f.explanation}
                  </p>
                </li>
              ))}
            </ul>
          )}
          <div className="mt-3 flex justify-end">
            <Button variant="ghost" onClick={() => void put.run([locale, latest!.id])} disabled={put.pending}>
              {t("dismiss")}
            </Button>
          </div>
        </section>
      )}
    </div>
  );
}
