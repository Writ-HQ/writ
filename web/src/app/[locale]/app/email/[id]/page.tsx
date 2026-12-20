import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { RefreshWhile } from "@/components/app/refresh-while";
import { NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { ComplianceCheck } from "@/components/email/compliance-check";
import { MailingEditor } from "@/components/email/mailing-editor";
import { MailingPicture } from "@/components/email/mailing-picture";
import { MailingContentView, MailingResults } from "@/components/email/mailing-results";
import { MailingReviewCard } from "@/components/email/review-card";
import { MailingStatusBadge } from "@/components/email/status";
import { SaveAsTemplateButton } from "@/components/email/template-actions";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { audienceOf, isUnsent, mailingToForm, refreshEvery } from "@/lib/email/email";
import { loadMailSettings } from "@/lib/email/server";
import { loadLists, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { zoneName } from "@/lib/workspace/time-zone";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import {
  cancelMailing,
  checkCompliance,
  chooseWinner,
  countAudience,
  createMailing,
  deleteMailing,
  dismissCheck,
  removeMailingPicture,
  saveAsTemplate,
  scheduleMailing,
  sendMailing,
  setMailingPicture,
  testMailing,
  unscheduleMailing,
  updateMailing,
} from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The mailing's name stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.email");
  return { title: `${t("metaTitle")} | Writ` };
}

// One mailing. A draft is edited, tested and sent here; once sent it is
// fixed, and the page shows how it went (reloading while it goes out).
export default async function MailingPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.email");
  const tc = await getTranslations("App.clock");
  if (!can(role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/mailings/{mailing_id}", { params: { path: { tenant_id: ws.current.id, mailing_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const mailing = orProblem(got, ctx);
  if (!mailing) throw new Error("mailing: could not be loaded");
  // Who a draft would go to is counted after the page renders, from the
  // send panel (decision 0031), so a large audience never holds it up.
  // The newest compliance check of the draft, if any (decision 0095).
  const checking = isUnsent(mailing.status)
    ? callApi(() =>
        ws.api.GET("/v1/tenants/{tenant_id}/suggestions", {
          params: { path: { tenant_id: ws.current.id }, query: { assistant: "compliance_check", subject_type: "mailing", subject_id: mailing.id, limit: 1 } },
        }),
      )
    : null;
  const [settings, lists, checks] = await Promise.all([loadMailSettings(ctx), loadLists(ctx), checking]);
  const latestCheck = checks?.ok ? (checks.data.data[0] ?? null) : null;
  const format = await getFormatter();
  const date = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeStyle: "short", timeZone: ws.current.timeZone });
  const audience = audienceOf(mailing.list_id, lists);
  const audienceText = audience.kind === "list" ? audience.name : t(`audience.${audience.kind}`);

  return (
    <div>
      <Link href="/app/email" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <p className="flex items-center gap-2 text-[14.5px] text-muted">
          <MailingStatusBadge status={mailing.status} />
        </p>
        <h1 className="mt-1 text-[24px] font-semibold tracking-[-0.02em]">{mailing.name}</h1>
        <p className="mt-1 text-[15px] text-muted">
          {mailing.started_at ? t("startedAt", { date: date(mailing.started_at) }) : t("edited", { date: date(mailing.updated_at) })}
          {mailing.finished_at && ` · ${t("finishedAt", { date: date(mailing.finished_at) })}`}
        </p>
      </div>
      <RefreshWhile active={refreshEvery(mailing) !== null} everyMs={refreshEvery(mailing) ?? undefined} />

      <div className="mt-8">
        {isUnsent(mailing.status) ? (
          <MailingEditor
            mailingId={mailing.id}
            initial={mailingToForm(mailing)}
            lists={lists}
            canSend={can(role, "mailing.send")}
            configured={settings?.configured ?? false}
            clicksCounted={settings?.clicks_counted ?? false}
            scheduling={{
              timeZone: ws.current.timeZone,
              zoneLabel: tc(`zones.${zoneName(ws.current.timeZone)}`),
              at: mailing.status === "scheduled" ? mailing.scheduled_at : null,
              failure: mailing.schedule_failure,
              refusal: mailing.status === "draft" ? mailing.review_refusal : null,
            }}
            actions={{ create: createMailing, update: updateMailing, test: testMailing, send: sendMailing, remove: deleteMailing, count: countAudience, schedule: scheduleMailing, unschedule: unscheduleMailing, saveAsTemplate }}
          />
        ) : null}
        {isUnsent(mailing.status) && checks?.ok ? (
          <div className="mt-5">
            <Card title={t("compliance.title")}>
              <ComplianceCheck mailingId={mailing.id} mailingUpdatedAt={mailing.updated_at} latest={latestCheck} check={checkCompliance} dismiss={dismissCheck} />
            </Card>
          </div>
        ) : null}
        {mailing.status === "draft" ? (
          <div className="mt-5">
            <MailingPicture mailingId={mailing.id} picture={mailing.picture} set={setMailingPicture} remove={removeMailingPicture} update={updateMailing} />
          </div>
        ) : (
          <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
            {mailing.status === "in_review" ? (
              <Card title={t("review.title")}>
                <MailingReviewCard
                  mailingId={mailing.id}
                  requestedAt={mailing.review_requested_at}
                  timeZone={ws.current.timeZone}
                  canWithdraw={can(role, "mailing.send")}
                  withdraw={unscheduleMailing}
                />
              </Card>
            ) : (
              <Card title={t("results.title")}>
                <MailingResults
                  mailing={mailing}
                  canCancel={can(role, "mailing.send")}
                  cancel={cancelMailing}
                  clicksCounted={settings?.clicks_counted ?? false}
                  timeZone={ws.current.timeZone}
                  choose={chooseWinner}
                />
              </Card>
            )}
            <div className="flex flex-col gap-5">
              <Card title={t("details")}>
                <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-[15px]">
                  <dt className="text-muted">{t("columns.audience")}</dt>
                  <dd>{audienceText}</dd>
                  <dt className="text-muted">{t("consent")}</dt>
                  <dd>{mailing.require_opt_in ? t("consentOptIn") : t("consentNotOptedOut")}</dd>
                </dl>
              </Card>
              <Card title={t("content")}>
                <MailingContentView mailing={mailing} />
                {(mailing.en || mailing.fr) && (
                  <div className="mt-4">
                    <SaveAsTemplateButton mailingId={mailing.id} name={mailing.name} save={saveAsTemplate} />
                  </div>
                )}
              </Card>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
