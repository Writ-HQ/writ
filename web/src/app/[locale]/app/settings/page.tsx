import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError } from "@/components/app/states";
import { Team, type TeamInvitation, type TeamMember } from "@/components/app/team";
import { EmailLanguageSetting } from "@/components/app/email-language";
import { WorkspaceClock } from "@/components/app/workspace-clock";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { ChecklistSetting } from "@/components/settings/checklist-setting";
import { SectionSettings } from "@/components/settings/section-settings";
import { choosableSections } from "@/components/dashboard/sections";
import { PlanSetting } from "@/components/settings/plan-setting";
import { RidingSetting } from "@/components/settings/riding-setting";
import { CustomFieldSettings } from "@/components/settings/custom-fields";
import { TagSettings, TopicSettings } from "@/components/settings/tags-and-topics";
import { buttonStyles } from "@/components/app/button";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi, type ApiResult } from "@/lib/api/call";
import type { ApiClient } from "@/lib/api/client";
import { getMe } from "@/lib/api/server";
import { ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { redirectForProblem } from "@/lib/auth/server";
import { loadTopics } from "@/lib/cases/server";
import { takesPayments } from "@/lib/payments/server";
import { loadFields, loadTags } from "@/lib/people/server";
import { loadDistrictSets, loadRiding } from "@/lib/places/server";
import { setChecklistHidden } from "@/lib/today/actions";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import type { ChosenSection } from "@/lib/workspace/workspace";

import { createTopic, deleteTopic, renameTopic } from "../casework/actions";
import {
  changeRole,
  createField,
  deleteField,
  deleteTag,
  findDistricts,
  invite,
  leaveWorkspace,
  removeMember,
  renameTag,
  revokeInvitation,
  setRiding,
  setSections,
  setEmailLanguage,
  setTimeZone,
  updateField,
} from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("settings")} | Writ` };
}

// Settings for the current workspace: its plan (comped, a trial and when
// it ends, or a subscription, which owners manage at Settings → Billing);
// its time zone; its riding (decision 0075); its team (who is in
// it and with what role, the invitations still open, and inviting
// someone); and, for owners and admins, what its records are organised
// by: custom fields on people, tags, and case topics. Platform admins can
// create another workspace from the workspace menu (/app/new-workspace). Email settings live with Email, and
// connected social accounts with the Inbox.
export default async function SettingsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const { session, api, current } = ws;
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.team");
  const tn = await getTranslations("Dashboard");
  const ts = await getTranslations("App.settings");

  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);

  const managesFields = can(current.role, "field.manage");
  const managesTags = can(current.role, "tag.manage");
  const managesTopics = can(current.role, "topic.manage");
  // One's own passkeys and second steps, where Writ runs its own sign-in.
  const ownSignIn = ownSignInConfigured();
  const payments = takesPayments(ws) && can(current.role, "payment.read");
  const [members, invitations, fields, tags, topics, riding, districtSets] = await Promise.all([
    can(current.role, "member.read") ? listMembers(api, current.id) : null,
    can(current.role, "member.manage") ? listInvitations(api, current.id) : null,
    managesFields ? loadFields(ctx) : [],
    managesTags ? loadTags(ctx) : [],
    managesTopics ? loadTopics(ctx) : [],
    loadRiding(ctx),
    can(current.role, "tenant.update") ? loadDistrictSets(ctx) : [],
  ]);

  // The page's sections, for the index at its top.
  const index = [
    { id: "plan", label: ts("index.plan") },
    { id: "time-zone", label: ts("index.timeZone") },
    { id: "email-language", label: ts("index.emailLanguage") },
    { id: "riding", label: ts("index.riding") },
    ...(can(current.role, "tenant.update")
      ? [
          { id: "sections", label: ts("index.sections") },
          { id: "checklist", label: ts("index.checklist") },
        ]
      : []),
    { id: "team", label: ts("index.team") },
    ...(managesFields ? [{ id: "custom-fields", label: ts("index.fields") }] : []),
    ...(managesTags ? [{ id: "tags", label: ts("index.tags") }] : []),
    ...(managesTopics ? [{ id: "topics", label: ts("index.topics") }] : []),
    ...(payments ? [{ id: "payments", label: ts("index.payments") }] : []),
  ];
  for (const r of [members, invitations]) if (r && !r.ok && r.problem !== "failed" && r.problem !== "unavailable") redirectForProblem(r.problem, session, locale);

  return (
    <div>
      <PageTitle
        title={tn("nav.settings")}
        description={tn("about.settings")}
        action={
          <div className="flex flex-wrap gap-2">
              {ownSignIn && (
                <Link href="/app/settings/sign-in" className={buttonStyles({ variant: "primary" })}>
                  {ts("signInMethods")}
                </Link>
              )}
              {can(current.role, "mailbox.manage_own") && (
                <Link href="/app/settings/email" className={buttonStyles({ variant: "primary" })}>
                  {ts("ownMailbox")}
                </Link>
              )}
              {can(current.role, "webhook.manage") && (
                <Link href="/app/settings/webhooks" className={buttonStyles({ variant: "primary" })}>
                  {ts("webhooks")}
                </Link>
              )}
              {can(current.role, "api_key.manage") && (
                <Link href="/app/settings/api-keys" className={buttonStyles({ variant: "primary" })}>
                  {ts("apiKeys")}
                </Link>
              )}
              {can(current.role, "audit.read") && (
                <Link href="/app/settings/activity" className={buttonStyles({ variant: "primary" })}>
                  {ts("activityLog")}
                </Link>
              )}
              {can(current.role, "breach.manage") ? (
                <Link href="/app/settings/breaches" className={buttonStyles({ variant: "primary" })}>
                  {ts("breaches")}
                </Link>
              ) : (
                can(current.role, "breach.report") && (
                  <Link href="/app/settings/breaches/new" className={buttonStyles({ variant: "primary" })}>
                    {ts("reportBreach")}
                  </Link>
                )
              )}
          </div>
        }
      />
      {index.length > 3 && (
        <nav aria-label={ts("index.label")} className="mt-6 flex flex-wrap gap-2">
          {index.map((s) => (
            <Link key={s.id} href={`#${s.id}`} className="press rounded-full bg-white px-3 py-1.5 text-[14.5px] text-ink/75 ring-1 ring-line hover:bg-panel hover:text-ink">
              {s.label}
            </Link>
          ))}
        </nav>
      )}
      <section id="plan" aria-labelledby="plan-heading" className="mt-8 scroll-mt-20">
        <PlanSetting headingId="plan-heading" billing={current.billing} timeZone={current.timeZone} canPay={can(current.role, "billing.manage")} />
      </section>
      <section id="time-zone" aria-labelledby="clock-heading" className="mt-8 scroll-mt-20">
        <WorkspaceClock headingId="clock-heading" zone={current.timeZone} canChange={can(current.role, "tenant.update")} save={setTimeZone} />
      </section>
      <section id="email-language" aria-labelledby="email-language-heading" className="mt-8 scroll-mt-20">
        <EmailLanguageSetting
          headingId="email-language-heading"
          language={current.emailLanguage}
          canChange={can(current.role, "tenant.update")}
          save={setEmailLanguage}
        />
      </section>
      {riding !== undefined && (
        <section id="riding" aria-labelledby="riding-heading" className="mt-8 scroll-mt-20">
          <RidingSetting
            headingId="riding-heading"
            riding={riding}
            sets={districtSets}
            canChange={can(current.role, "tenant.update")}
            save={setRiding}
            find={findDistricts}
          />
        </section>
      )}
      {can(current.role, "tenant.update") && (
        <section id="sections" aria-labelledby="sections-heading" className="mt-8 scroll-mt-20">
          <SectionSettings
            headingId="sections-heading"
            choosable={choosableSections(current.packs).map((s) => s.key as ChosenSection)}
            shown={current.sections}
            save={setSections}
          />
        </section>
      )}
      {can(current.role, "tenant.update") && (
        <section id="checklist" aria-labelledby="checklist-heading" className="mt-8 scroll-mt-20">
          <ChecklistSetting headingId="checklist-heading" hidden={current.checklistHidden} save={setChecklistHidden} />
        </section>
      )}
      <section id="team" aria-labelledby="team-heading" className="mt-8 scroll-mt-20">
        {members && !members.ok ? (
          <>
            <h2 id="team-heading" className="sr-only">
              {t("title")}
            </h2>
            <LoadError title={t("loadError")} body={t("loadErrorBody")} />
          </>
        ) : (
          <Team
            headingId="team-heading"
            workspaceName={current.name}
            role={current.role}
            myUserId={me.data.id}
            members={members?.ok ? members.data : null}
            invitations={invitations?.ok ? invitations.data : null}
            actions={{ changeRole, removeMember, leaveWorkspace, invite, revokeInvitation }}
          />
        )}
      </section>
      {managesFields && (
        <section id="custom-fields" aria-labelledby="fields-heading" className="mt-8 scroll-mt-20">
          <CustomFieldSettings headingId="fields-heading" fields={fields} create={createField} update={updateField} remove={deleteField} />
        </section>
      )}
      {managesTags && (
        <section id="tags" aria-labelledby="tags-heading" className="mt-8 scroll-mt-20">
          <TagSettings headingId="tags-heading" tags={tags} rename={renameTag} remove={deleteTag} />
        </section>
      )}
      {managesTopics && (
        <section id="topics" aria-labelledby="topics-heading" className="mt-8 scroll-mt-20">
          <TopicSettings headingId="topics-heading" topics={topics} create={createTopic} rename={renameTopic} remove={deleteTopic} />
        </section>
      )}
      {payments && (
        <section id="payments" aria-labelledby="payments-heading" className="mt-8 scroll-mt-20">
          <Card>
            <h2 id="payments-heading" className="text-[16px] font-semibold">
              {ts("payments.title")}
            </h2>
            <p className="mt-1 text-[15px] text-muted">{ts("payments.body")}</p>
            <div className="mt-3">
              <Link href="/app/settings/payments" className={buttonStyles({ variant: "primary" })}>
                {ts("payments.open")}
              </Link>
            </div>
          </Card>
        </section>
      )}
    </div>
  );
}

/** A team is small; more than 500 would be paged here first. */
const MAX_PAGES = 5;

async function listMembers(api: ApiClient, tenantId: string): Promise<ApiResult<TeamMember[]>> {
  const all: TeamMember[] = [];
  let cursor: string | undefined;
  for (let page = 0; page < MAX_PAGES; page++) {
    const got = await callApi(() =>
      api.GET("/v1/tenants/{tenant_id}/members", { params: { path: { tenant_id: tenantId }, query: { limit: 100, ...(cursor ? { cursor } : {}) } } }),
    );
    if (!got.ok) return got;
    all.push(...got.data.data.map(({ id, user_id, display_name, email, role, created_at }) => ({ id, user_id, display_name, email, role, created_at })));
    cursor = got.data.page.next_cursor ?? undefined;
    if (!cursor) break;
  }
  return { ok: true, data: all };
}

async function listInvitations(api: ApiClient, tenantId: string): Promise<ApiResult<TeamInvitation[]>> {
  const all: TeamInvitation[] = [];
  let cursor: string | undefined;
  for (let page = 0; page < MAX_PAGES; page++) {
    const got = await callApi(() =>
      api.GET("/v1/tenants/{tenant_id}/invitations", { params: { path: { tenant_id: tenantId }, query: { limit: 100, ...(cursor ? { cursor } : {}) } } }),
    );
    if (!got.ok) return got;
    all.push(...got.data.data.map(({ id, email, role, delivery, emailed_at, email_rejected_at, expires_at }) => ({
        id, email, role, delivery, emailed_at: emailed_at ?? null, email_rejected_at: email_rejected_at ?? null, expires_at,
      })),
    );
    cursor = got.data.page.next_cursor ?? undefined;
    if (!cursor) break;
  }
  return { ok: true, data: all };
}
