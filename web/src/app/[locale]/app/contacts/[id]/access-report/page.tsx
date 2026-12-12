import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { LoadError, NoAccess } from "@/components/app/states";
import { PrintReport } from "@/components/contacts/print-report";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { typeName } from "@/lib/memberships/memberships";
import { hasMemberships, loadTypes } from "@/lib/memberships/server";
import { formatCents } from "@/lib/payments/payments";
import type { TimelineItem } from "@/lib/activities/activities";
import type { components } from "@/lib/api/schema.gen";
import { collect, PAGE, reportFileName, type Collected } from "@/lib/people/access-report";
import { eventTitle } from "@/lib/events/events";
import { petitionTitle } from "@/lib/petitions/petitions";
import { hasPetitions } from "@/lib/petitions/server";
import { addressLines, displayPhone, fieldToText, fullName } from "@/lib/people/people";
import { loadFields } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { dayText } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

type Props = { params: Promise<{ locale: string; id: string }> };
type Task = components["schemas"]["Task"];

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.accessReport");
  return { title: `${t("metaTitle")} — Writ` };
}

// Everything Writ holds about one person, on one page to print or save as
// a PDF, to answer their request for access (decision 0042). Owners and
// admins only; the API records each report in the audit log before
// anything is read, and nothing shows if it refuses.
export default async function AccessReportPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.accessReport");
  if (!can(ws.current.role, "export.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const tenant = ws.current.id;
  const path = { tenant_id: tenant, person_id: id };

  const recorded = await callApi(() => ws.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/access-report", { params: { path } }));
  if (!recorded.ok && recorded.status === 404) notFound();
  const person = recorded.ok ? await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path } })) : null;
  if (!person?.ok) return <LoadError title={t("loadError")} body={t("loadErrorBody")} />;
  const p = person.data;

  const tasksOf = (status: "open" | "done") =>
    collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/tasks", { params: { path: { tenant_id: tenant }, query: { person_id: id, status, limit: PAGE, cursor } } })));
  const members = hasMemberships(ws);
  const signs = hasPetitions(ws);
  const answers = can(ws.current.role, "event.read");
  const [fields, consent, household, cases, threads, mailings, memberships, types, signatures, timeline, openTasks, doneTasks, events] = await Promise.all([
    loadFields({ ...ws, locale }),
    collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/consent", { params: { path, query: { limit: PAGE, cursor } } }))),
    p.household
      ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/households/{household_id}", { params: { path: { tenant_id: tenant, household_id: p.household!.id } } }))
      : null,
    collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases", { params: { path: { tenant_id: tenant }, query: { person_id: id, limit: PAGE, cursor } } }))),
    collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-threads", { params: { path: { tenant_id: tenant }, query: { person_id: id, limit: PAGE, cursor } } }))),
    collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/mailings", { params: { path, query: { limit: PAGE, cursor } } }))),
    members
      ? collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/memberships", { params: { path: { tenant_id: tenant }, query: { person_id: id, limit: PAGE, cursor } } })))
      : null,
    members ? loadTypes({ ...ws, locale }) : null,
    signs
      ? collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/petition-signatures", { params: { path, query: { limit: PAGE, cursor } } })))
      : null,
    collect((cursor) =>
      callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/timeline", { params: { path, query: { show: ["activities"], limit: PAGE, cursor } } })),
    ),
    tasksOf("open"),
    tasksOf("done"),
    answers
      ? collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/events", { params: { path, query: { limit: PAGE, cursor } } })))
      : null,
  ]);
  // Activities come from the timeline, which carries each one whole.
  const activities: Collected<NonNullable<TimelineItem["activity"]>> = timeline.ok
    ? { ok: true, complete: timeline.complete, items: timeline.items.flatMap((item) => (item.activity ? [item.activity] : [])) }
    : { ok: false };
  const tasks: Collected<Task> =
    openTasks.ok && doneTasks.ok ? { ok: true, complete: openTasks.complete && doneTasks.complete, items: [...openTasks.items, ...doneTasks.items] } : { ok: false };

  // Each case's notes, documents and email; each conversation's messages.
  const caseDetails = cases.ok
    ? await Promise.all(
        cases.items.map(async (c) => {
          const cp = { tenant_id: tenant, case_id: c.id };
          const [notes, documents, emails] = await Promise.all([
            collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/notes", { params: { path: cp, query: { limit: PAGE, cursor } } }))),
            collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/documents", { params: { path: cp, query: { limit: PAGE, cursor } } }))),
            collect((cursor) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/case-emails", { params: { path: { tenant_id: tenant }, query: { case_id: c.id, limit: PAGE, cursor } } }))),
          ]);
          return { c, notes, documents, emails };
        }),
      )
    : [];
  // Each membership again, for its terms (a list leaves them out).
  const membershipDetails = memberships?.ok
    ? await Promise.all(
        memberships.items.map(async (m) => {
          const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/memberships/{membership_id}", { params: { path: { tenant_id: tenant, membership_id: m.id } } }));
          return { m, full: got.ok ? got.data : null };
        }),
      )
    : [];
  const threadDetails = threads.ok
    ? await Promise.all(
        threads.items.map(async (th) => ({
          th,
          messages: await collect((cursor) =>
            callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-threads/{thread_id}/messages", { params: { path: { tenant_id: tenant, thread_id: th.id }, query: { limit: PAGE, cursor } } })),
          ),
        })),
      )
    : [];

  const format = await getFormatter();
  const tz = ws.current.timeZone;
  const when = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeStyle: "short", timeZone: tz });
  const day = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeZone: tz });
  const now = new Date();
  const tc = await getTranslations("App.consent");
  const tcase = await getTranslations("App.cases");
  const tm = await getTranslations("App.memberships");
  const te = await getTranslations("App.events.status");
  const ta = await getTranslations("App.person.timeline");
  const valued = fields.filter((f) => fieldToText(f.kind, p.fields[f.id]) !== "");

  return (
    <div>
      {/* Printing shows the report alone, without the app around it. */}
      <style>{`@media print { body * { visibility: hidden; } #access-report, #access-report * { visibility: visible; } #access-report { position: absolute; inset: 0 auto auto 0; width: 100%; } }`}</style>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Link href={`/app/contacts/${id}`} className="text-[13px] text-muted hover:text-ink">
          ← {t("back")}
        </Link>
        <PrintReport label={t("print")} fileName={reportFileName(now.toISOString().slice(0, 10))} />
      </div>
      <p className="mt-3 max-w-2xl text-[13.5px] leading-[1.55] text-muted">{t("intro")}</p>

      <article id="access-report" className="mt-6 flex flex-col gap-7 rounded-[20px] bg-white p-8 text-[13.5px] leading-[1.55] ring-1 ring-line print:ring-0">
        <header>
          <h1 className="text-[24px] font-semibold tracking-[-0.02em]">{t("title", { name: fullName(p) ?? t("unnamed") })}</h1>
          <p className="mt-1 text-muted">{t("madeBy", { workspace: ws.current.name, date: when(now.toISOString()) })}</p>
        </header>

        <Part title={t("details")}>
          <Rows
            rows={[
              [t("name"), fullName(p) ?? t("none")],
              [t("language"), t(`languages.${p.language}`)],
              [t("emails"), p.emails.length ? p.emails.join(", ") : t("none")],
              [t("phones"), p.phones.length ? p.phones.map((ph) => displayPhone(ph.number)).join(", ") : t("none")],
              [t("address"), household?.ok ? addressLines(household.data.address).join(", ") : t("none")],
              [t("tags"), p.tags.length ? p.tags.map((tag) => tag.name).join(", ") : t("none")],
              [t("added"), when(p.created_at)],
              [t("changed"), when(p.updated_at)],
              ...valued.map((f): [string, string] => [f.label, fieldToText(f.kind, p.fields[f.id])]),
            ]}
          />
        </Part>

        <Part title={t("consent")} state={consent}>
          {consent.ok &&
            (consent.items.length === 0 ? (
              <p className="text-muted">{t("noneRecorded")}</p>
            ) : (
              <ul className="flex flex-col gap-1">
                {consent.items.map((e) => (
                  <li key={e.id}>
                    {when(e.occurred_at)} · {tc(`channels.${e.channel}`)}: {tc(`statuses.${e.status}`)} ({tc(`sources.${e.source}`)}){e.note ? ` — ${e.note}` : ""}
                  </li>
                ))}
              </ul>
            ))}
        </Part>

        <Part title={t("cases")} state={cases}>
          {cases.ok && caseDetails.length === 0 && <p className="text-muted">{t("noneRecorded")}</p>}
          {caseDetails.map(({ c, notes, documents, emails }) => (
            <section key={c.id} className="mt-3 break-inside-avoid border-t border-line pt-3 first:mt-0 first:border-0 first:pt-0">
              <h3 className="font-semibold">
                #{c.number} · {c.summary}
              </h3>
              <Rows
                rows={[
                  [t("status"), tcase(`status.${c.status}`)],
                  [t("topic"), c.topic?.name ?? t("none")],
                  [t("agency"), [c.agency, c.agency_contact, c.agency_reference].filter(Boolean).join(", ") || t("none")],
                  [t("consentToAct"), t(`consentToActLevel.${c.consent_to_act}`)],
                  [t("opened"), day(c.created_at)],
                  [t("closed"), c.closed_at ? day(c.closed_at) : t("none")],
                ]}
              />
              <h4 className="mt-2 font-medium">{t("notes")}</h4>
              <Listed state={notes} empty={t("noneRecorded")} failed={t("partFailed")} incomplete={t("incomplete")}>
                {(n) => (
                  <li key={n.id} className="whitespace-pre-wrap">
                    <span className="text-muted">{when(n.created_at)}:</span> {n.body}
                  </li>
                )}
              </Listed>
              <h4 className="mt-2 font-medium">{t("documents")}</h4>
              <Listed state={documents} empty={t("noneRecorded")} failed={t("partFailed")} incomplete={t("incomplete")}>
                {(d) => (
                  <li key={d.id}>
                    {d.name} <span className="text-muted">({day(d.created_at)})</span>
                  </li>
                )}
              </Listed>
              <h4 className="mt-2 font-medium">{t("emails")}</h4>
              <Listed state={emails} empty={t("noneRecorded")} failed={t("partFailed")} incomplete={t("incomplete")}>
                {(e) => (
                  <li key={e.id}>
                    {e.subject} <span className="text-muted">({when(e.received_at)})</span>
                  </li>
                )}
              </Listed>
            </section>
          ))}
        </Part>

        <Part title={t("activities")} state={activities}>
          {activities.ok &&
            (activities.items.length === 0 ? (
              <p className="text-muted">{t("noneRecorded")}</p>
            ) : (
              <ul className="flex flex-col gap-2">
                {activities.items.map((a) => (
                  <li key={a.id} className="break-inside-avoid whitespace-pre-wrap">
                    <span className="text-muted">
                      {when(a.occurred_at)} · {ta(`kinds.${a.kind}`)}
                      {a.recorded_by ? ` · ${t("recordedBy", { name: a.recorded_by.display_name || t("formerMember") })}` : ""}:
                    </span>{" "}
                    {a.summary}
                    {a.details && <span className="block text-ink/85">{a.details}</span>}
                  </li>
                ))}
              </ul>
            ))}
        </Part>

        <Part title={t("tasks")} state={tasks}>
          {tasks.ok &&
            (tasks.items.length === 0 ? (
              <p className="text-muted">{t("noneRecorded")}</p>
            ) : (
              <ul className="flex flex-col gap-2">
                {tasks.items.map((task) => (
                  <li key={task.id} className="break-inside-avoid whitespace-pre-wrap">
                    {[
                      task.title,
                      task.done && task.done_at ? t("taskDone", { date: day(task.done_at) }) : t("taskOpen"),
                      task.due_on && t("taskDue", { date: dayText(format, task.due_on) }),
                      t("taskAdded", { date: day(task.created_at) }),
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                    {task.notes && <span className="block text-ink/85">{task.notes}</span>}
                  </li>
                ))}
              </ul>
            ))}
        </Part>

        <Part title={t("conversations")} state={threads}>
          {threads.ok && threadDetails.length === 0 && <p className="text-muted">{t("noneRecorded")}</p>}
          {threadDetails.map(({ th, messages }) => (
            <section key={th.id} className="mt-3 break-inside-avoid border-t border-line pt-3 first:mt-0 first:border-0 first:pt-0">
              <h3 className="font-semibold">{t("conversationOn", { platform: th.platform, account: th.account_name })}</h3>
              <Listed state={messages} empty={t("noneRecorded")} failed={t("partFailed")} incomplete={t("incomplete")}>
                {(m) => (
                  <li key={m.id} className="whitespace-pre-wrap">
                    <span className="text-muted">
                      {when(m.occurred_at)} · {t(`direction.${m.direction}`)}:
                    </span>{" "}
                    {m.text ?? t("attachmentOnly")}
                  </li>
                )}
              </Listed>
            </section>
          ))}
        </Part>

        <Part title={t("mailings")} state={mailings}>
          {mailings.ok &&
            (mailings.items.length === 0 ? (
              <p className="text-muted">{t("noneRecorded")}</p>
            ) : (
              <ul className="flex flex-col gap-1">
                {mailings.items.map((m) => (
                  <li key={m.id}>
                    {m.sent_at ? when(m.sent_at) : t("notSent")} · {(m.language === "fr" ? m.subject_fr : m.subject_en) ?? m.subject_en ?? m.subject_fr ?? m.name} · {m.email}
                    {m.unsubscribed_at ? ` · ${t("unsubscribed", { date: day(m.unsubscribed_at) })}` : ""}
                  </li>
                ))}
              </ul>
            ))}
        </Part>

        {memberships && (
          <Part title={t("memberships")} state={memberships}>
            {memberships.ok && membershipDetails.length === 0 && <p className="text-muted">{t("noneRecorded")}</p>}
            {membershipDetails.map(({ m, full }) => {
              const type = types?.find((y) => y.id === m.type_id);
              return (
                <section key={m.id} className="mt-3 break-inside-avoid border-t border-line pt-3 first:mt-0 first:border-0 first:pt-0">
                  <h3 className="font-semibold">
                    {type ? typeName(type, locale) : tm("table.membership")} · {tm(`status.${m.status}`)}
                  </h3>
                  <Rows
                    rows={[
                      [tm("joined"), m.joined_on ? dayText(format, m.joined_on) : tm("notYet")],
                      [tm("ends"), m.ends_on ? dayText(format, m.ends_on) : m.joined_on ? tm("table.forLife") : t("none")],
                      ...(m.cancelled_at ? [[tm("cancelledOn"), when(m.cancelled_at)] as [string, string]] : []),
                    ]}
                  />
                  {full === null ? (
                    <p className="font-medium text-bad">{t("partFailed")}</p>
                  ) : (
                    <ul className="mt-2 flex flex-col gap-1">
                      {full.terms.map((term) => (
                        <li key={term.id}>
                          {term.ends_on ? tm("termDays", { from: dayText(format, term.starts_on), to: dayText(format, term.ends_on) }) : tm("termForLife", { from: dayText(format, term.starts_on) })}
                          {" · "}
                          {[tm(`paidBy.${term.paid_by}`), term.amount_cents !== null && formatCents(term.amount_cents, locale), term.note].filter(Boolean).join(" · ")}
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              );
            })}
          </Part>
        )}

        {signatures && (
          <Part title={t("petitions")} state={signatures}>
            {signatures.ok &&
              (signatures.items.length === 0 ? (
                <p className="text-muted">{t("noneRecorded")}</p>
              ) : (
                <ul className="flex flex-col gap-1">
                  {signatures.items.map((s) => (
                    <li key={s.id} className="whitespace-pre-wrap">
                      {[
                        day(s.signed_at),
                        petitionTitle(s.petition, s.language) + (s.petition.deleted ? ` (${t("petitionDeleted")})` : ""),
                        s.status === "removed" && s.removed_at ? t("signatureRemoved", { date: day(s.removed_at) }) : t(`signature.${s.status}`),
                        s.postal_code && t("postalCode", { code: s.postal_code }),
                        s.keep_informed && t("askedForEmail"),
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                      {s.comment && <span className="block text-ink/85">{t("comment", { comment: s.comment })}</span>}
                    </li>
                  ))}
                </ul>
              ))}
          </Part>
        )}

        {events && (
          <Part title={t("events")} state={events}>
            {events.ok &&
              (events.items.length === 0 ? (
                <p className="text-muted">{t("noneRecorded")}</p>
              ) : (
                <ul className="flex flex-col gap-1">
                  {events.items.map((e) => (
                    <li key={e.id}>
                      {[
                        day(e.starts_at),
                        eventTitle(e, locale) + (e.event_deleted ? ` (${t("eventDeleted")})` : e.event_cancelled ? ` (${t("eventCancelled")})` : ""),
                        te(e.status),
                        t(e.source === "public" ? "answeredOnPage" : "addedByTeam", { date: day(e.created_at) }),
                      ].join(" · ")}
                    </li>
                  ))}
                </ul>
              ))}
          </Part>
        )}

        <footer className="border-t border-line pt-4 text-[12.5px] text-muted">{t("footer")}</footer>
      </article>
    </div>
  );
}

function Part({ title, state, children }: { title: string; state?: Collected<unknown>; children: ReactNode }) {
  return (
    <section>
      <h2 className="mb-2 text-[16px] font-semibold tracking-[-0.01em]">{title}</h2>
      {state && !state.ok ? <PartProblem kind="failed" /> : children}
      {state?.ok && !state.complete && <PartProblem kind="incomplete" />}
    </section>
  );
}

async function PartProblem({ kind }: { kind: "failed" | "incomplete" }) {
  const t = await getTranslations("App.accessReport");
  return (
    <p className="font-medium text-bad" role="alert">
      {t(kind === "failed" ? "partFailed" : "incomplete")}
    </p>
  );
}

function Rows({ rows }: { rows: [string, string][] }) {
  return (
    <dl className="grid grid-cols-[minmax(0,12rem)_minmax(0,1fr)] gap-x-4 gap-y-1">
      {rows.map(([k, v], i) => (
        <div key={i} className="contents">
          <dt className="text-muted">{k}</dt>
          <dd className="whitespace-pre-wrap">{v}</dd>
        </div>
      ))}
    </dl>
  );
}

function Listed<T>({ state, empty, failed, incomplete, children }: { state: Collected<T>; empty: string; failed: string; incomplete: string; children: (item: T) => ReactNode }) {
  if (!state.ok) return <p className="font-medium text-bad">{failed}</p>;
  if (state.items.length === 0) return <p className="text-muted">{empty}</p>;
  return (
    <>
      <ul className="flex flex-col gap-1">{state.items.map(children)}</ul>
      {!state.complete && <p className="font-medium text-bad">{incomplete}</p>}
    </>
  );
}
