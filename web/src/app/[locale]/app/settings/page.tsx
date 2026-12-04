import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { CreateWorkspace } from "@/components/app/create-workspace";
import { LoadError } from "@/components/app/states";
import { Team, type TeamInvitation, type TeamMember } from "@/components/app/team";
import { WorkspaceClock } from "@/components/app/workspace-clock";
import { PageTitle } from "@/components/dashboard/kit";
import { routing } from "@/i18n/routing";
import { callApi, type ApiResult } from "@/lib/api/call";
import type { ApiClient } from "@/lib/api/client";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { createWorkspace } from "@/lib/workspace/actions";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { changeRole, invite, leaveWorkspace, removeMember, revokeInvitation, setTimeZone } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("settings")} — Writ` };
}

// Settings for the current workspace: its time zone, and its team (who is
// in it and with what role, the invitations still open, and inviting
// someone). Platform admins can also create another workspace here.
export default async function SettingsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api, current } = await requireWorkspace(locale);
  const t = await getTranslations("App.team");
  const tn = await getTranslations("Dashboard");

  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);

  const [members, invitations] = await Promise.all([
    can(current.role, "member.read") ? listMembers(api, current.id) : null,
    can(current.role, "member.manage") ? listInvitations(api, current.id) : null,
  ]);
  for (const r of [members, invitations]) if (r && !r.ok && r.problem !== "failed" && r.problem !== "unavailable") redirectForProblem(r.problem, session, locale);

  return (
    <div>
      <PageTitle title={tn("nav.settings")} description={tn("about.settings")} />
      <section aria-labelledby="clock-heading" className="mt-8">
        <WorkspaceClock headingId="clock-heading" zone={current.timeZone} canChange={can(current.role, "tenant.update")} save={setTimeZone} />
      </section>
      <section aria-labelledby="team-heading" className="mt-8">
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
      {me.data.platform_admin && (
        <section aria-labelledby="new-workspace-heading" className="mt-8">
          <CreateWorkspace headingId="new-workspace-heading" create={createWorkspace} />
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
