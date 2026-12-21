import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { CaseAgent } from "@/components/cases/case-agent";
import { CaseDocuments } from "@/components/cases/case-documents";
import { EmailList } from "@/components/cases/case-email";
import { CaseForm } from "@/components/cases/case-form";
import { CaseHistory } from "@/components/cases/case-history";
import { CaseNotes } from "@/components/cases/case-notes";
import { DeleteCase } from "@/components/cases/delete-case";
import { AttentionDot, StatusBadge } from "@/components/cases/status";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { caseToForm } from "@/lib/cases/cases";
import { loadCaseTeam, loadTopics } from "@/lib/cases/server";
import { WriteEmail } from "@/components/mailboxes/write-email";
import { readiness } from "@/lib/mailboxes/emails";
import { fullName } from "@/lib/people/people";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { sendEmail } from "../../contacts/emails/actions";
import { addNote, approveStep, deleteCase, deleteDocument, dismissIntake, restoreCase, setCaseAgent, updateCase, uploadDocument } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The summary stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.case");
  return { title: `${t("metaTitle")} | Writ` };
}

// One case: its details (edited in place), notes, documents and history.
export default async function CasePage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.case");
  if (!can(role, "case.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const path = { tenant_id: ws.current.id, case_id: id };
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}", { params: { path } }));
  if (!got.ok && got.status === 404) notFound();
  const kase = orProblem(got, ctx);
  if (!kase) throw new Error("case: could not be loaded");

  const [notes, documents, emails, history, topics, team, agent, agentSteps] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/notes", { params: { path, query: { limit: 50 } } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/documents", { params: { path, query: { limit: 100 } } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/case-emails", { params: { path: { tenant_id: ws.current.id }, query: { case_id: id, limit: 50 } } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/history", { params: { path, query: { limit: 50 } } })),
    loadTopics(ctx),
    loadCaseTeam(ctx),
    // The case agent (decision 0098) and its last steps.
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/agent", { params: { path } })),
    callApi(() =>
      ws.api.GET("/v1/tenants/{tenant_id}/suggestions", {
        params: { path: { tenant_id: ws.current.id }, query: { assistant: "case_agent", subject_type: "case", subject_id: id, limit: 10 } },
      }),
    ),
  ]);
  // Writing to the person from one's own mailbox (decision 0086), about
  // this case.
  const writesEmail = can(role, "case.write") && can(role, "person.write") && can(role, "mailbox.manage_own") && !kase.person.deleted;
  const [mailboxState, emailPerson] = writesEmail
    ? await Promise.all([
        callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/mailbox", { params: { path: { tenant_id: ws.current.id } } })),
        callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ws.current.id, person_id: kase.person.id } } })),
      ])
    : [null, null];
  const format = await getFormatter();
  const write = can(role, "case.write");
  const person = fullName(kase.person) ?? t("unnamed");

  return (
    <div>
      <Link href="/app/casework" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-2 text-[14.5px] text-muted">
            <span className="tabular-nums">#{kase.number}</span>
            <StatusBadge status={kase.status} />
            {kase.needs_attention && (
              <span className="flex items-center gap-1.5 text-warning">
                <AttentionDot label={t("attention")} />
                {t("attention")}
              </span>
            )}
          </p>
          <h1 className="mt-1 text-[24px] font-semibold tracking-[-0.02em]">{kase.summary}</h1>
          <p className="mt-1 text-[15px] text-muted">
            {t.rich("for", {
              person: () =>
                kase.person.deleted ? (
                  <span className="line-through">{person}</span>
                ) : (
                  <Link href={`/app/contacts/${kase.person.id}`} className="font-medium text-ink underline-offset-2 hover:underline">
                    {person}
                  </Link>
                ),
            })}
            {" · "}
            {t("opened", { date: format.dateTime(new Date(kase.created_at), { dateStyle: "medium", timeZone: ws.current.timeZone }) })}
            {kase.closed_at && ` · ${t("closed", { date: format.dateTime(new Date(kase.closed_at), { dateStyle: "medium", timeZone: ws.current.timeZone }) })}`}
          </p>
        </div>
        {emailPerson?.ok && (
          <WriteEmail
            personId={kase.person.id}
            addresses={emailPerson.data.emails}
            caseId={id}
            readiness={readiness(mailboxState?.ok ? mailboxState.data : null)}
            optedOut={emailPerson.data.consent.email === "opted_out"}
            timeZone={ws.current.timeZone}
            send={sendEmail}
          />
        )}
        {can(role, "case.delete") && <DeleteCase caseId={id} number={kase.number} remove={deleteCase} restore={restoreCase} />}
      </div>

      <div className="mt-8 grid items-start gap-5 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        <div className="flex flex-col gap-5">
          {agent.ok && (
            <Card title={t("agent.title")}>
              <CaseAgent
                key={agentSteps.ok ? (agentSteps.data.data[0]?.id ?? "none") : "none"}
                caseId={id}
                agent={agent.data}
                steps={agentSteps.ok ? agentSteps.data.data : []}
                canWrite={write}
                closed={kase.status === "closed"}
                timeZone={ws.current.timeZone}
                set={setCaseAgent}
                approve={approveStep}
                dismiss={dismissIntake}
              />
            </Card>
          )}
          <Card title={t("notes")}>
            <CaseNotes caseId={id} notes={notes.ok ? notes.data.data : null} canWrite={write} add={addNote} />
          </Card>
          <Card title={t("documents.title")}>
            <CaseDocuments
              caseId={id}
              documents={documents.ok ? documents.data.data : null}
              canWrite={write}
              canDelete={can(role, "case.delete")}
              upload={uploadDocument}
              remove={deleteDocument}
            />
          </Card>
          <Card title={t("email")}>
            <EmailList emails={emails.ok ? emails.data.data : null} showCase={false} />
          </Card>
          <Card title={t("history")}>
            <CaseHistory events={history.ok ? history.data.data : null} topics={topics} team={team} />
          </Card>
        </div>
        <Card title={t("details")}>
          {write ? (
            <CaseForm personId={null} caseId={id} initial={caseToForm(kase)} topics={topics} team={team} update={updateCase} />
          ) : (
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-[15px]">
              <dt className="text-muted">{t("topic")}</dt>
              <dd>{kase.topic?.name ?? "—"}</dd>
              <dt className="text-muted">{t("assignee")}</dt>
              <dd>{kase.assignee?.display_name || "—"}</dd>
              <dt className="text-muted">{t("due")}</dt>
              <dd>{kase.due_on ? format.dateTime(new Date(`${kase.due_on}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" }) : "—"}</dd>
              <dt className="text-muted">{t("agency")}</dt>
              <dd>{[kase.agency, kase.agency_reference].filter(Boolean).join(" · ") || "—"}</dd>
            </dl>
          )}
        </Card>
      </div>
    </div>
  );
}
