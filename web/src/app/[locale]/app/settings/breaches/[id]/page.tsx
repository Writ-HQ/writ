import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { AffectedForm, AssessmentForm, CloseControls, DetailsForm, NoticeDraft, NotifyForm, type ExportChoice } from "@/components/breaches/breach-forms";
import { buttonStyles } from "@/components/app/button";
import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { missing, stepsDone, suggestedCommissioner, type BreachEvent, type Step } from "@/lib/breaches/breaches";
import { drafts, loadBreach } from "@/lib/breaches/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { closeBreach, draftNoticeMailing, reopenBreach, updateBreach } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.breaches");
  return { title: `${t("title")} — Writ` };
}

async function StepCard({ n, step, done, children }: { n: number; step: Step; done: boolean; children: ReactNode }) {
  const t = await getTranslations("App.breaches.steps");
  return (
    <section aria-labelledby={`step-${step}`} className="rounded-[20px] bg-white p-6 ring-1 ring-line">
      <header className="mb-4 flex flex-wrap items-baseline justify-between gap-2">
        <div>
          <p className="text-[12px] font-medium tracking-wide text-muted uppercase">{t("label", { n })}</p>
          <h2 id={`step-${step}`} className="text-[16px] font-semibold">
            {t(`${step}.title`)}
          </h2>
          <p className="text-[13px] text-muted">{t(`${step}.hint`)}</p>
        </div>
        <span className={`rounded-full px-2.5 py-0.5 text-[12px] ${done ? "bg-ink text-white" : "bg-panel text-ink/70"}`}>{done ? t("done") : t("todo")}</span>
      </header>
      {children}
    </section>
  );
}

// One breach, worked through in five steps (decision 0070): what
// happened, who is affected, the assessment, notifying, and closing. Owners
// only; a closed breach is read-only until reopened.
export default async function BreachPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.breaches");
  if (!can(ws.current.role, "breach.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const ctx = { ...ws, locale };
  const breach = await loadBreach(ctx, id);
  if (breach === "missing") notFound();
  if (!breach) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;

  const path = { tenant_id: ws.current.id };
  const [tenant, exportsPage, events] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}", { params: { path } })),
    can(ws.current.role, "export.manage") ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/exports", { params: { path, query: { limit: 50 } } })) : null,
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/breaches/{breach_id}/events", { params: { path: { ...path, breach_id: id } } })),
  ]);
  const format = await getFormatter();
  const zone = ws.current.timeZone;
  const when = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeZone: zone });
  const name = (p: { display_name: string } | null) => p?.display_name || t("history.someone");

  const exportChoices: ExportChoice[] = (exportsPage?.ok ? exportsPage.data.data : []).map((x) => ({
    id: x.id,
    label: t("fields.exportOption", {
      date: when(x.created_at),
      people: x.people_count === null ? t("fields.exportPeopleUnknown") : t("people", { count: x.people_count }),
    }),
  }));
  const suggested = suggestedCommissioner(tenant.ok ? tenant.data.province : null);
  const locked = breach.status === "closed";
  const done = stepsDone(breach);
  const notice = breach.real_risk ? await drafts(breach, ws.current.name) : null;

  return (
    <div>
      <Link href="/app/settings/breaches" className="text-[13px] text-muted hover:text-ink">
        ← {t("backToList")}
      </Link>
      <div className="mt-3">
        <PageTitle
          title={`${t("number", { number: breach.number })} · ${breach.title}`}
          description={breach.reported_by ? t("fields.reportedBy", { name: name(breach.reported_by), date: when(breach.created_at) }) : undefined}
          action={
            <div className="flex flex-wrap items-center gap-2">
              <span className={`rounded-full px-2.5 py-1 text-[12.5px] ring-1 ring-line ${locked ? "text-muted" : "font-medium"}`}>{t(`statuses.${breach.status}`)}</span>
              <Link href={`/app/settings/breaches/${id}/report`} className={buttonStyles({})}>
                {t("printReport")}
              </Link>
            </div>
          }
        />
      </div>
      <p className="mt-3 max-w-2xl text-[12.5px] leading-[1.5] text-muted">{t("disclaimer")}</p>
      {locked && <p className="mt-3 rounded-xl bg-panel px-4 py-3 text-[13.5px]">{t("close.closedNote")}</p>}

      <div className="mt-6 flex flex-col gap-4">
        <StepCard n={1} step="details" done={done.details}>
          <DetailsForm key={breach.updated_at} breach={breach} update={updateBreach} locked={locked} />
        </StepCard>
        <StepCard n={2} step="affected" done={done.affected}>
          <AffectedForm key={breach.updated_at} breach={breach} update={updateBreach} locked={locked} exports={exportChoices} />
        </StepCard>
        <StepCard n={3} step="assessment" done={done.assessment}>
          <AssessmentForm key={breach.updated_at} breach={breach} update={updateBreach} locked={locked} />
          {breach.assessed_at && <p className="mt-3 text-[12.5px] text-muted">{t("fields.assessedBy", { name: name(breach.assessed_by), date: when(breach.assessed_at) })}</p>}
        </StepCard>
        <StepCard n={4} step="notifying" done={done.notifying}>
          <NotifyForm key={breach.updated_at} breach={breach} update={updateBreach} locked={locked} suggested={suggested} />
          {notice && (
            <div className="mt-6 border-t border-line pt-5">
              <h3 className="mb-2 text-[14.5px] font-semibold">{t("notice.title")}</h3>
              <NoticeDraft
                key={breach.updated_at}
                en={notice.en}
                fr={notice.fr}
                name={t("noticeText.mailingName", { number: breach.number })}
                listId={breach.export?.list_id ?? null}
                draft={draftNoticeMailing}
                canDraft={!locked && can(ws.current.role, "mailing.write")}
              />
            </div>
          )}
        </StepCard>
        <StepCard n={5} step="close" done={done.close}>
          <CloseControls
            breach={breach}
            missing={missing(breach)}
            close={closeBreach}
            reopen={reopenBreach}
            closedBy={breach.closed_at ? t("close.closedBy", { name: name(breach.closed_by), date: when(breach.closed_at) }) : null}
          />
        </StepCard>

        <History events={events.ok ? events.data.data : []} when={when} name={name} locale={locale} />
      </div>
    </div>
  );
}

async function History({ events, when, name, locale }: { events: BreachEvent[]; locale: string; when: (iso: string) => string; name: (p: BreachEvent["actor"]) => string }) {
  const t = await getTranslations("App.breaches.history");
  if (events.length === 0) return null;
  const list = new Intl.ListFormat(locale, { style: "long", type: "conjunction" });
  return (
    <section aria-labelledby="breach-history" className="rounded-[20px] bg-white p-6 ring-1 ring-line">
      <h2 id="breach-history" className="mb-3 text-[16px] font-semibold">
        {t("title")}
      </h2>
      <ol className="flex flex-col gap-2 text-[13.5px]">
        {events.map((e) => (
          <li key={e.id} className="flex flex-wrap justify-between gap-x-4">
            <span>{t(`actions.${e.action}`, { name: name(e.actor), parts: list.format(e.parts.map((p) => t(`parts.${p}`))) })}</span>
            <time dateTime={e.created_at} className="text-muted">
              {when(e.created_at)}
            </time>
          </li>
        ))}
      </ol>
    </section>
  );
}
