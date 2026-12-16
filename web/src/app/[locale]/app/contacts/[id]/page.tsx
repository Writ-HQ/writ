import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { buttonStyles } from "@/components/app/button";
import { NoAccess } from "@/components/app/states";
import { ConsentPanel } from "@/components/contacts/consent-panel";
import { DeletePerson } from "@/components/contacts/delete-person";
import { DuplicatesPanel } from "@/components/contacts/duplicates-panel";
import { HouseholdPanel } from "@/components/contacts/household-panel";
import { HouseholdRiding } from "@/components/contacts/household-riding";
import { OrganisationsPanel } from "@/components/contacts/organisations-panel";
import { RelationshipsPanel } from "@/components/contacts/relationships-panel";
import { TimelinePanel } from "@/components/contacts/timeline-panel";
import { TaskList } from "@/components/tasks/task-list";
import { Card } from "@/components/dashboard/kit";
import { MembershipsTable } from "@/components/memberships/memberships-table";
import { PaymentsTable } from "@/components/payments/payments-table";
import { RequestPayment } from "@/components/payments/request-payment";
import { VolunteeringCard } from "@/components/shifts/volunteering-card";
import { PersonEvents } from "@/components/events/person-events";
import { PendingEmails, WriteEmail } from "@/components/mailboxes/write-email";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { visibleSources } from "@/lib/activities/activities";
import { callApi } from "@/lib/api/call";
import { displayPhone, fieldToText, fullName, initialsOf } from "@/lib/people/people";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { loadMemberships, loadTypes, readsMemberships } from "@/lib/memberships/server";
import { loadPaymentAccount, loadPayments } from "@/lib/payments/server";
import { loadHouseholdPlace, loadRiding } from "@/lib/places/server";
import { loadFields, orProblem } from "@/lib/people/server";
import { loadSkills, loadVolunteering, readsShifts } from "@/lib/shifts/server";
import { loadPersonEvents, readsEvents } from "@/lib/events/server";
import { readiness } from "@/lib/mailboxes/emails";
import { loadTaskTeam } from "@/lib/tasks/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

import { deletePerson, mergePeople, moveHousehold, movePerson, recordConsent, restorePerson, searchPeople } from "../actions";
import { changeActivity, deleteActivity, loadTimeline, logActivity } from "../activities/actions";
import { addTask, changeTask, deleteTask } from "../../tasks/actions";
import { requestPayment, stopMonthly } from "../../payments/actions";
import { changeHours, deleteHours, logHours, setVolunteering } from "../../shifts/actions";
import { sendEmail } from "../emails/actions";
import { addRelationship, linkOrganisation, removeRelationship, searchOrganisations, unlinkOrganisation } from "../organisations/actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The person's name stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.person");
  return { title: `${t("metaTitle")} | Writ` };
}

// One person: how to reach them, where they live, what they agreed to,
// their custom fields and cases, and possible duplicates to merge.
export default async function PersonPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.person");
  if (!can(role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }

  const path = { tenant_id: ws.current.id, person_id: id };
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path } }));
  if (!got.ok && got.status === 404) notFound();
  const person = orProblem(got, ctx);
  if (!person) throw new Error("person: could not be loaded");

  const me = await getMe(ws.session);
  if (!me.ok) redirectForProblem(me.problem, ws.session, locale);
  // Writing from one's own mailbox (decision 0086).
  const writesEmail = can(role, "person.write") && can(role, "mailbox.manage_own");
  const [mailboxState, pendingEmails] = writesEmail
    ? await Promise.all([
        callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/mailbox", { params: { path: { tenant_id: ws.current.id } } })),
        callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/emails", { params: { path } })),
      ])
    : [null, null];
  const [fields, history, duplicates, household, cases, organisations, relationships, payments, paymentAccount, timeline, tasks, team, memberships, membershipTypes, volunteering, skills, personEvents, place, riding] = await Promise.all([
    loadFields(ctx),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/consent", { params: { path, query: { limit: 20 } } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/duplicates", { params: { path } })),
    person.household
      ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/households/{household_id}", { params: { path: { tenant_id: ws.current.id, household_id: person.household!.id } } }))
      : null,
    can(role, "case.read")
      ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/cases", { params: { path: { tenant_id: ws.current.id }, query: { person_id: id, limit: 20 } } }))
      : null,
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/organisations", { params: { path } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/relationships", { params: { path } })),
    loadPayments(ctx, { personId: id, limit: 10 }),
    loadPaymentAccount(ctx),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/timeline", { params: { path, query: { limit: 25 } } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/tasks", { params: { path: { tenant_id: ws.current.id }, query: { person_id: id, limit: 50 } } })),
    loadTaskTeam(ctx),
    loadMemberships(ctx, { personId: id, limit: 50 }),
    loadTypes(ctx),
    loadVolunteering(ctx, id),
    loadSkills(ctx),
    loadPersonEvents(ctx, id),
    person.household ? loadHouseholdPlace(ctx, person.household.id) : null,
    person.household ? loadRiding(ctx) : null,
  ]);
  const format = await getFormatter();
  const write = can(role, "person.write");
  const name = fullName(person);
  const valued = fields.filter((f) => fieldToText(f.kind, person.fields[f.id]) !== "");
  const tc = await getTranslations("App.cases");

  return (
    <div>
      <Link href="/app/contacts" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-center gap-4">
        <span className="flex size-12 shrink-0 items-center justify-center rounded-full bg-accent-bright text-[16px] font-medium">{initialsOf(person)}</span>
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-[26px] font-semibold tracking-[-0.02em]">{name ?? t("unnamed")}</h1>
          <p className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[15px] text-muted">
            <span>{t("speaks", { language: person.language })}</span>
            <span>{t("added", { date: format.dateTime(new Date(person.created_at), { dateStyle: "medium", timeZone: ws.current.timeZone }) })}</span>
            {person.tags.map((tag) => (
              <span key={tag.id} className="rounded-full bg-ink/[0.05] px-2 py-0.5 text-[13.5px] text-ink/70">
                {tag.name}
              </span>
            ))}
          </p>
        </div>
        <div className="flex gap-2">
          {writesEmail && (
            <WriteEmail
              personId={id}
              addresses={person.emails}
              readiness={readiness(mailboxState?.ok ? mailboxState.data : null)}
              optedOut={person.consent.email === "opted_out"}
              timeZone={ws.current.timeZone}
              send={sendEmail}
            />
          )}
          {can(role, "case.write") && (
            <Link href={`/app/casework/new?person=${id}`} className={buttonStyles({})}>
              {t("openCase")}
            </Link>
          )}
          {write && (
            <Link href={`/app/contacts/${id}/edit`} className={buttonStyles({})}>
              {t("edit")}
            </Link>
          )}
          {can(role, "export.manage") && (
            <Link href={`/app/contacts/${id}/access-report`} className={buttonStyles({})}>
              {t("accessReport")}
            </Link>
          )}
          {can(role, "person.delete") && <DeletePerson personId={id} name={name} remove={deletePerson} restore={restorePerson} />}
        </div>
      </div>

      <div className="mt-8 grid gap-5 lg:grid-cols-2">
        <Section title={t("reach")}>
          {person.emails.length === 0 && person.phones.length === 0 ? (
            <p className="text-[15px] text-muted">{t("noReach")}</p>
          ) : (
            <ul className="flex flex-col gap-2 text-[15px]">
              {person.emails.map((e, i) => (
                <li key={e} className="flex items-center justify-between gap-3">
                  <a href={`mailto:${e}`} className="truncate text-ink underline-offset-2 hover:underline">
                    {e}
                  </a>
                  {i === 0 && person.emails.length > 1 && <span className="text-[13.5px] text-muted">{t("main")}</span>}
                </li>
              ))}
              {person.phones.map((p) => (
                <li key={p.number} className="flex items-center justify-between gap-3">
                  <a href={`tel:${p.number}`} className="text-ink underline-offset-2 hover:underline">
                    {displayPhone(p.number)}
                  </a>
                  <span className="text-[13.5px] text-muted">{t(`phoneKinds.${p.kind}`)}</span>
                </li>
              ))}
            </ul>
          )}
          {pendingEmails?.ok && <PendingEmails emails={pendingEmails.data.items} timeZone={ws.current.timeZone} />}
        </Section>

        <Section title={t("household")}>
          <HouseholdPanel
            personId={id}
            household={household?.ok ? household.data : null}
            canWrite={write}
            movePerson={movePerson}
            moveHousehold={moveHousehold}
          />
          {place && <HouseholdRiding place={place} ridingSetId={riding?.set.id ?? null} />}
        </Section>

        <Section title={t("organisations.title")}>
          <OrganisationsPanel
            personId={id}
            links={organisations.ok ? organisations.data.data : null}
            canWrite={write}
            search={searchOrganisations}
            link={linkOrganisation}
            unlink={unlinkOrganisation}
          />
        </Section>

        <Section title={t("relationships.title")}>
          <RelationshipsPanel
            personId={id}
            relationships={relationships.ok ? relationships.data.data : null}
            canWrite={write}
            search={searchPeople}
            add={addRelationship}
            remove={removeRelationship}
          />
        </Section>

        {payments && (
          <Section title={t("payments")}>
            <div className="flex flex-col gap-4">
              <PaymentsTable payments={payments.data} showPerson={false} stop={can(role, "payment.request") ? stopMonthly : undefined} />
              {paymentAccount?.status === "active" && can(role, "payment.request") && (
                <details className="text-[15px]">
                  <summary className="cursor-pointer font-medium">{t("requestPayment")}</summary>
                  <div className="mt-3">
                    <RequestPayment request={requestPayment} personId={id} />
                  </div>
                </details>
              )}
            </div>
          </Section>
        )}

        {readsMemberships(ws) && (
          <Section title={t("memberships")}>
            <div className="flex flex-col gap-4">
              {memberships && membershipTypes ? (
                <MembershipsTable memberships={memberships.data} types={membershipTypes} showPerson={false} />
              ) : (
                <p className="text-[15px] text-muted">{t("membershipsError")}</p>
              )}
              {can(role, "membership.write") && (
                <div>
                  <Link href={`/app/memberships/new?person=${id}`} className={buttonStyles({ size: "sm" })}>
                    {t("addMembership")}
                  </Link>
                </div>
              )}
            </div>
          </Section>
        )}

        {readsShifts(ws) && (
          <Section title={t("volunteering")}>
            {volunteering && skills ? (
              <VolunteeringCard
                personId={id}
                volunteering={volunteering.volunteering}
                hours={volunteering.hours}
                more={volunteering.more}
                skills={skills}
                timeZone={ws.current.timeZone}
                today={todayIn(ws.current.timeZone)}
                canWrite={can(role, "shift.write")}
                actions={{ setVolunteering, logHours, changeHours, deleteHours }}
              />
            ) : (
              <p className="text-[15px] text-muted">{t("volunteeringError")}</p>
            )}
          </Section>
        )}

        {readsEvents(ws) && (
          <Section title={t("events")}>
            {personEvents ? (
              <PersonEvents events={personEvents.data} more={personEvents.more} timeZone={ws.current.timeZone} />
            ) : (
              <p className="text-[15px] text-muted">{t("eventsError")}</p>
            )}
          </Section>
        )}

        <Section title={t("consent")}>
          <ConsentPanel personId={id} consent={person.consent} history={history.ok ? history.data.data : null} canWrite={write} record={recordConsent} />
        </Section>

        {fields.length > 0 && (
          <Section title={t("fields")}>
            {valued.length === 0 ? (
              <p className="text-[15px] text-muted">{t("noFields")}</p>
            ) : (
              <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] gap-x-4 gap-y-2 text-[15px]">
                {valued.map((f) => {
                  const v = fieldToText(f.kind, person.fields[f.id]);
                  return (
                    <div key={f.id} className="contents">
                      <dt className="text-muted">{f.label}</dt>
                      <dd>{f.kind === "yes_no" ? t(v === "yes" ? "yes" : "no") : f.kind === "date" ? format.dateTime(new Date(`${v}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" }) : v}</dd>
                    </div>
                  );
                })}
              </dl>
            )}
          </Section>
        )}

        {cases && (
          <Section title={t("cases")}>
            {!cases.ok ? (
              <p className="text-[15px] text-muted">{t("casesError")}</p>
            ) : cases.data.data.length === 0 ? (
              <p className="text-[15px] text-muted">{t("noCases")}</p>
            ) : (
              <ul className="flex flex-col divide-y divide-line text-[15px]">
                {cases.data.data.map((c) => (
                  <li key={c.id} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
                    <span className="text-muted tabular-nums">#{c.number}</span>
                    <Link href={`/app/casework/${c.id}`} className="min-w-0 flex-1 truncate underline-offset-2 hover:underline">
                      {c.summary}
                    </Link>
                    <span className="text-[13.5px] text-muted">{tc(`status.${c.status}`)}</span>
                  </li>
                ))}
              </ul>
            )}
          </Section>
        )}
      </div>

      <section className="mt-5">
        <Card title={t("tasks")} action={<Link href="/app/tasks" className="text-[14.5px] text-muted hover:text-ink">{t("allTasks")}</Link>}>
          {tasks.ok ? (
            <TaskList
              tasks={tasks.data.data}
              team={team}
              me={me.data.id}
              today={todayIn(ws.current.timeZone)}
              canWrite={write}
              personId={id}
              empty={t("noTasks")}
              actions={{ add: addTask, change: changeTask, remove: deleteTask }}
            />
          ) : (
            <p className="text-[15px] text-muted">{t("tasksError")}</p>
          )}
        </Card>
      </section>

      <section className="mt-5">
        <Card title={t("timeline.title")}>
          <TimelinePanel
            personId={id}
            initial={timeline.ok ? timeline.data : null}
            sources={visibleSources(role, ws.current.packs)}
            canWrite={write}
            timeZone={ws.current.timeZone}
            actions={{ log: logActivity, change: changeActivity, remove: deleteActivity, load: loadTimeline }}
          />
        </Card>
      </section>

      {duplicates.ok && duplicates.data.data.length > 0 && (
        <section className="mt-5">
          <DuplicatesPanel
            personId={id}
            canMerge={write}
            duplicates={duplicates.data.data.map((d) => ({
              id: d.person.id,
              first_name: d.person.first_name,
              last_name: d.person.last_name,
              email: d.person.emails[0] ?? null,
              phone: d.person.phones[0]?.number ?? null,
              reasons: d.reasons,
            }))}
            merge={mergePeople}
          />
        </section>
      )}
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card title={title}>{children}</Card>
  );
}
