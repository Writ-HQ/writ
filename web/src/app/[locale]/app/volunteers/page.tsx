import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { LoadError, NoAccess } from "@/components/app/states";
import { InviteButton } from "@/components/app/team";
import { PageTitle } from "@/components/dashboard/kit";
import { VolunteersView } from "@/components/volunteers/volunteers-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { allPages } from "@/lib/api/pages";
import { orProblem } from "@/lib/people/server";
import { toAssignable, volunteersOf } from "@/lib/volunteers/volunteers";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { invite } from "../settings/actions";
import { setListAccess } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("volunteers")} — Writ` };
}

// The workspace's volunteers and the lists each may work on (decision
// 0017). Two reads: the team and every list with its assignees, matched
// here, so the page costs the same however many volunteers there are.
export default async function VolunteersPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.volunteers");

  // A volunteer (no member.read) does not see this section in the sidebar;
  // reached anyway, they are told where their own lists are.
  if (!can(role, "member.read")) {
    return (
      <div>
        <PageTitle title={tn("nav.volunteers")} />
        <div className="mt-6">
          <NoAccess title={t("selfTitle")} body={t("selfBody")} />
          {can(role, "list.read") && (
            <div className="mt-4 flex justify-center">
              <Link href="/app/contacts" className={buttonStyles({ variant: "primary" })}>
                {t("selfAction")}
              </Link>
            </div>
          )}
        </div>
      </div>
    );
  }

  const tenant = ws.current.id;
  const [members, lists, invitations] = await Promise.all([
    allPages((query) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/members", { params: { path: { tenant_id: tenant }, query } }))),
    allPages((query) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/lists", { params: { path: { tenant_id: tenant }, query } }))),
    can(role, "member.manage")
      ? allPages((query) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/invitations", { params: { path: { tenant_id: tenant }, query } })))
      : null,
  ]);
  const team = orProblem(members, ctx);
  const all = orProblem(lists, ctx);
  const open = invitations ? orProblem(invitations, ctx) : null;

  const manageTeam = can(role, "member.manage");
  const action = manageTeam ? <InviteButton role={role} invite={invite} defaultRole="volunteer" label={t("invite")} /> : undefined;

  return (
    <div>
      <PageTitle title={tn("nav.volunteers")} description={tn("about.volunteers")} action={action} />
      {team && all ? (
        <VolunteersView
          volunteers={volunteersOf(team)}
          lists={all.map(toAssignable)}
          invited={(open ?? []).filter((i) => i.role === "volunteer").map(({ id, email, expires_at }) => ({ id, email, expires_at }))}
          canAssign={can(role, "list.manage")}
          canInvite={manageTeam}
          setListAccess={setListAccess}
        />
      ) : (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      )}
    </div>
  );
}
