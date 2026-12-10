"use client";

import { useFormatter, useLocale, useNow, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import type { ActionResult } from "@/lib/actions/result";
import { cn } from "@/lib/cn";
import {
  canChoose,
  clickRate,
  dailyTrialLimit,
  fallbackAt,
  groupsBusy,
  isGoing,
  languagesOf,
  mailingPictureSrc,
  progressOf,
  reportedCounts,
  resultLines,
  testSplit,
  type Mailing,
  type Variant,
} from "@/lib/email/email";

import { useMailAction } from "./use-mail-action";

/**
 * What happened to a mailing once sent: how far it has got, what could not
 * be sent, and what the mail provider has reported since. Owners and
 * admins can stop one still going out.
 */
export function MailingResults({
  mailing,
  canCancel,
  cancel,
  clicksCounted,
  timeZone,
  choose,
}: {
  mailing: Mailing;
  canCancel: boolean;
  cancel: (locale: string, id: string) => Promise<ActionResult>;
  /** Whether this server counts clicks, which decides how a subject test's winner is chosen. */
  clicksCounted: boolean;
  timeZone: string;
  choose: (locale: string, id: string, variant: Variant) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.email.results");
  const format = useFormatter();
  const locale = useLocale();
  const stop = useMailAction(cancel, "cancel");
  const progress = progressOf(mailing);
  const s = mailing.stats;
  if (!progress || !s) return <p className="text-[13.5px] text-muted">{t("none")}</p>;
  const n = (v: number) => format.number(v);
  const lines = resultLines(s);
  // While a subject test runs, the bar shows its groups going out (decision 0061).
  const split = mailing.status === "testing" ? testSplit(mailing) : null;
  const bar = split
    ? {
        done: split.done,
        total: split.groups,
        percent: split.groups === 0 ? 100 : Math.floor((split.done / split.groups) * 100),
      }
    : progress;

  return (
    <div className="flex flex-col gap-5">
      <div>
        <div className="flex items-baseline justify-between gap-3 text-[13.5px]">
          <span className="font-medium">
            {split
              ? groupsBusy(mailing)
                ? t("testGoing", { done: split.done, total: split.groups })
                : t("testWaiting", { groups: split.groups, rest: split.rest })
              : mailing.status === "sending"
                ? t("going", { done: progress.done, total: progress.total })
                : mailing.status === "cancelled"
                  ? t("stoppedSummary", { sent: s.sent, total: progress.total })
                  : t("finished", { total: progress.total })}
          </span>
          <span className="tabular-nums text-muted">{bar.percent}%</span>
        </div>
        <div
          className="mt-2 h-2 overflow-hidden rounded-full bg-ink/[0.06]"
          role="progressbar"
          aria-label={t("progressLabel")}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={bar.percent}
        >
          <div className={cn("h-full rounded-full", mailing.status === "cancelled" ? "bg-warning" : "bg-accent")} style={{ width: `${bar.percent}%` }} />
        </div>
      </div>

      {mailing.held_until && isGoing(mailing.status) && (
        <p role="note" className="rounded-xl bg-warning/10 px-3.5 py-3 text-[13px] leading-[1.55] text-ink/85">
          {t("held", {
            limit: n(dailyTrialLimit),
            date: format.dateTime(new Date(mailing.held_until), { dateStyle: "medium", timeStyle: "short", timeZone }),
          })}
        </p>
      )}

      {mailing.ab_test && mailing.stats_by_variant && (
        <SubjectTestResults mailing={mailing} clicksCounted={clicksCounted} timeZone={timeZone} canChoose={canCancel} choose={choose} />
      )}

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

      {canCancel && isGoing(mailing.status) && (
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

/**
 * A subject test (decision 0061): each group's subject and what happened
 * to it side by side, when the test ends and what happens then, and,
 * for owners and admins, choosing the winner once both groups are sent.
 */
function SubjectTestResults({
  mailing,
  clicksCounted,
  timeZone,
  canChoose: mayChoose,
  choose,
}: {
  mailing: Mailing;
  clicksCounted: boolean;
  timeZone: string;
  canChoose: boolean;
  choose: (locale: string, id: string, variant: Variant) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.email.results.test");
  const format = useFormatter();
  const locale = useLocale();
  const pick = useMailAction(choose, "winner");
  const groups = mailing.stats_by_variant!;
  const test = mailing.ab_test!;
  const written = languagesOf(mailing);
  const when = (iso: string) =>
    format.dateTime(new Date(iso), {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone,
    });
  const n = (v: number) => format.number(v);
  const rate = (v: number | null) => (v === null ? "—" : format.number(v / 100, { style: "percent", maximumFractionDigits: 1 }));
  // Checked again every minute, so "ends" becomes "ended" without a reload.
  const now = useNow({ updateInterval: 60_000 });
  const subjects: Record<Variant, string[]> = {
    a: written.map((l) => mailing[l]!.subject),
    b: written.map((l) => (l === "en" ? test.subject_en : test.subject_fr) ?? ""),
  };
  const winner = mailing.winner;
  const ends = mailing.test_ends_at;
  const ended = ends !== null && Date.parse(ends) <= now.getTime();
  const choosable = canChoose(mailing);

  let status: string | null = null;
  if (winner && mailing.status === "cancelled") {
    status = t("won.stopped", { variant: winner.variant.toUpperCase(), date: when(winner.chosen_at) });
  } else if (winner) {
    status = t(`won.${winner.how}`, {
      variant: winner.variant.toUpperCase(),
      date: when(winner.chosen_at),
    });
  } else if (mailing.status === "testing" && ends) {
    const next = clicksCounted ? t("thenClicks") : t("thenChoose", { date: when(fallbackAt(ends)) });
    status = `${ended ? t("ended", { date: when(ends) }) : t("ends", { date: when(ends) })} ${next}`;
  } else if (mailing.status === "cancelled") {
    status = t("stoppedBeforeWinner");
  }

  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-[13px] font-semibold">{t("title", { percent: test.share })}</h3>
      {status && <p className="text-[13.5px] leading-[1.55]">{status}</p>}
      <div className="grid gap-3 sm:grid-cols-2">
        {(["a", "b"] as const).map((v) => {
          const g = groups[v];
          const won = winner?.variant === v;
          return (
            <section
              key={v}
              className={cn("flex flex-col gap-2 rounded-xl bg-panel px-3.5 py-3", won && "ring-2 ring-good/40")}
              aria-label={t("group", { variant: v.toUpperCase() })}
            >
              <p className="flex items-center justify-between gap-2 text-[12.5px] text-muted">
                <span>{t("group", { variant: v.toUpperCase() })}</span>
                {won && <span className="rounded-full bg-good/10 px-2 py-0.5 text-[12px] font-medium text-good">{t("winner")}</span>}
              </p>
              {subjects[v].map((subject, i) => (
                <p key={written[i]} lang={written[i]} className="text-[14px] font-semibold">
                  {subject}
                </p>
              ))}
              <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-[13px]">
                <dt className="text-muted">{t("sent")}</dt>
                <dd className="tabular-nums">{n(g.sent)}</dd>
                <dt className="text-muted">{t("delivered")}</dt>
                <dd className="tabular-nums">{n(g.delivered)}</dd>
                {clicksCounted && (
                  <>
                    <dt className="text-muted">{t("clicked")}</dt>
                    <dd className="tabular-nums">
                      {`${n(g.clicked)} (${rate(clickRate(g))})`}
                    </dd>
                  </>
                )}
                <dt className="text-muted">{t("unsubscribed")}</dt>
                <dd className="tabular-nums">{n(g.unsubscribed)}</dd>
                <dt className="text-muted">{t("bouncedOrSpam")}</dt>
                <dd className="tabular-nums">{n(g.bounced + g.complained)}</dd>
              </dl>
              {mayChoose && choosable && (
                <ConfirmButton
                  size="md"
                  variant="secondary"
                  title={t("chooseTitle", { variant: v.toUpperCase() })}
                  description={t("chooseBody", { variant: v.toUpperCase() })}
                  confirmLabel={t("chooseConfirm", {
                    variant: v.toUpperCase(),
                  })}
                  onConfirm={async () => (await pick.run([locale, mailing.id, v], t("chosen"))).ok}
                >
                  {t("choose", { variant: v.toUpperCase() })}
                </ConfirmButton>
              )}
            </section>
          );
        })}
      </div>
      {mailing.status === "testing" && !winner && (
        <p className="text-[12.5px] leading-[1.5] text-muted">{groupsBusy(mailing) ? t("busyHint") : mayChoose ? t("chooseHint") : t("askToChoose")}</p>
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
            {mailing.ab_test && (
              <p className="mt-0.5 text-[13px] text-muted">
                {t("subjectB")} <span className="font-medium text-ink">{(l === "en" ? mailing.ab_test.subject_en : mailing.ab_test.subject_fr) ?? ""}</span>
              </p>
            )}
            <p className="mt-2 text-[13.5px] leading-[1.6] whitespace-pre-line text-ink/85">{c.body}</p>
          </section>
        );
      })}
    </div>
  );
}
