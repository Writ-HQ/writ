"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import type { ActionResult } from "@/lib/actions/result";
import { cn } from "@/lib/cn";
import { languagesOf, mailingPictureSrc, progressOf, reportedCounts, resultLines, type Mailing } from "@/lib/email/email";

import { useMailAction } from "./use-mail-action";

/**
 * What happened to a mailing once sent: how far it has got, what could not
 * be sent, and what the mail provider has reported since. Owners and
 * admins can stop one still going out.
 */
export function MailingResults({ mailing, canCancel, cancel }: { mailing: Mailing; canCancel: boolean; cancel: (locale: string, id: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.email.results");
  const format = useFormatter();
  const locale = useLocale();
  const stop = useMailAction(cancel, "cancel");
  const progress = progressOf(mailing);
  const s = mailing.stats;
  if (!progress || !s) return <p className="text-[13.5px] text-muted">{t("none")}</p>;
  const n = (v: number) => format.number(v);
  const lines = resultLines(s);

  return (
    <div className="flex flex-col gap-5">
      <div>
        <div className="flex items-baseline justify-between gap-3 text-[13.5px]">
          <span className="font-medium">
            {mailing.status === "sending"
              ? t("going", { done: progress.done, total: progress.total })
              : mailing.status === "cancelled"
                ? t("stoppedSummary", { sent: s.sent, total: progress.total })
                : t("finished", { total: progress.total })}
          </span>
          <span className="tabular-nums text-muted">{progress.percent}%</span>
        </div>
        <div
          className="mt-2 h-2 overflow-hidden rounded-full bg-ink/[0.06]"
          role="progressbar"
          aria-label={t("progressLabel")}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={progress.percent}
        >
          <div className={cn("h-full rounded-full", mailing.status === "cancelled" ? "bg-warning" : "bg-accent")} style={{ width: `${progress.percent}%` }} />
        </div>
      </div>

      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label={t("sent")} value={n(s.sent)} />
        <Stat label={t("waiting")} value={n(s.waiting)} />
        <Stat label={t("failed")} value={n(s.failed)} tone={s.failed > 0 ? "bad" : undefined} />
        <Stat label={t("cancelled")} value={n(s.cancelled)} />
      </dl>
      {s.failed > 0 && <p className="text-[12.5px] leading-[1.5] text-muted">{t("failedHint")}</p>}

      <div>
        <h3 className="text-[13px] font-semibold">{t("reportedTitle")}</h3>
        {lines.length > 0 && (
          <ul className="mt-2 flex list-disc flex-col gap-1 pl-5 text-[13.5px] leading-[1.5]">
            {lines.map((l) => (
              <li key={l.key}>{l.key === "nothingYet" ? t("plain.nothingYet") : l.key === "delivered" ? t("plain.delivered", { count: l.count, of: l.of }) : t(`plain.${l.key}`, { count: l.count })}</li>
            ))}
          </ul>
        )}
        <p className="mt-2 text-[12.5px] leading-[1.5] text-muted">{t("reportedHint")}</p>
        <dl className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-3">
          {reportedCounts.map((k) => (
            <Stat key={k} label={t(k)} value={n(s[k])} />
          ))}
        </dl>
      </div>

      {canCancel && mailing.status === "sending" && (
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-line pt-4">
          <p className="text-[12.5px] text-muted">{t("cancelHint")}</p>
          <ConfirmButton
            size="md"
            variant="danger-ghost"
            danger
            title={t("cancelTitle")}
            description={t("cancelBody")}
            confirmLabel={t("cancelConfirm")}
            onConfirm={async () => (await stop.run([locale, mailing.id], t("stopped"))).ok}
          >
            {t("cancel")}
          </ConfirmButton>
        </div>
      )}
    </div>
  );
}

function Stat({ label, value, tone }: { label: string; value: string; tone?: "bad" }) {
  return (
    <div className="rounded-xl bg-panel px-3.5 py-3">
      <dt className="text-[12.5px] text-muted">{label}</dt>
      <dd className={cn("mt-0.5 text-[18px] font-semibold tabular-nums tracking-[-0.01em]", tone === "bad" && "text-bad")}>{value}</dd>
    </div>
  );
}

/** A sent mailing's words, each language as it went out. */
export function MailingContentView({ mailing }: { mailing: Mailing }) {
  const t = useTranslations("App.email.form");
  const locale = useLocale();
  const written = languagesOf(mailing);
  if (written.length === 0) return <p className="text-[13.5px] text-muted">{t("noVersions")}</p>;
  const pic = mailing.picture;
  return (
    <div className="flex flex-col gap-5">
      {pic && (
        // eslint-disable-next-line @next/next/no-img-element -- comes through the app's own route, which holds the token
        <img
          src={mailingPictureSrc(locale, mailing.id, pic.id)}
          alt={pic.alt[locale === "fr" ? "fr" : "en"] || pic.alt.en || pic.alt.fr}
          width={pic.width}
          height={pic.height}
          className="h-auto w-full rounded-lg ring-1 ring-line"
        />
      )}
      {written.map((l) => {
        const c = mailing[l]!;
        return (
          <section key={l} lang={l}>
            <h3 className="text-[12.5px] font-medium text-muted">{t(`version.${l}`)}</h3>
            <p className="mt-1 text-[14px] font-semibold">{c.subject}</p>
            <p className="mt-2 text-[13.5px] leading-[1.6] whitespace-pre-line text-ink/85">{c.body}</p>
          </section>
        );
      })}
    </div>
  );
}
