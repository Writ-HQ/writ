import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { OwnMailbox } from "@/components/settings/own-mailbox";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { connectMailbox, disconnectMailbox } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.ownMailbox");
  return { title: `${t("title")} | Writ` };
}

// Your email (decision 0086): the mailbox one connects to send one's
// invitations from, in this workspace. Each person's own; owners, admins
// and staff.
export default async function OwnMailboxPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.ownMailbox");
  if (!can(ws.current.role, "mailbox.manage_own")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [state, me] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/mailbox", { params: { path: { tenant_id: ws.current.id } } })),
    getMe(ws.session),
  ]);
  if (!state.ok && state.problem !== "failed" && state.problem !== "unavailable") redirectForProblem(state.problem, ws.session, locale);

  return (
    <div>
      <Link href="/app/settings" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description", { workspace: ws.current.name })} />
      </div>
      <div className="mt-6 max-w-3xl">
        {!state.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : !state.data.available ? (
          <EmptyState title={t("notConfigured")} body={t("notConfiguredBody")} />
        ) : (
          <OwnMailbox
            mailbox={state.data.mailbox ?? null}
            displayName={me.ok ? me.data.display_name : ""}
            connect={connectMailbox}
            disconnect={disconnectMailbox}
          />
        )}
      </div>
    </div>
  );
}
