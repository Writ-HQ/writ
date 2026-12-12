import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { AdminTabs } from "@/components/app/admin-tabs";
import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

type Props = { children: ReactNode; params: Promise<{ locale: string }> };

// The admin panel (decision 0075), for Writ's platform admins: counts
// across Writ, mailings waiting for review and what the team did. It is
// part of no workspace, so it needs none. Layouts do not render again on
// navigation between its tabs, so each page asks the API itself, and the
// API refuses anyone who is not a platform admin; this only spares
// everyone else a page of errors.
export default async function AdminLayout({ children, params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session } = await workspaceContext(locale);
  const t = await getTranslations("App.admin");
  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);
  if (!me.data.platform_admin) return <NoAccess title={t("notAllowedTitle")} body={t("notAllowedBody")} />;
  return (
    <div className="max-w-4xl">
      <PageTitle title={t("title")} description={t("description")} />
      <div className="mt-5">
        <AdminTabs />
      </div>
      <div className="mt-6">{children}</div>
    </div>
  );
}
