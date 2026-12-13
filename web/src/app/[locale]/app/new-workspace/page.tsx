import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { CreateWorkspace } from "@/components/app/create-workspace";
import { WorkspaceSetup } from "@/components/app/workspace-setup";
import { NoAccess } from "@/components/app/states";
import { Glyph, PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { createWorkspace, previewSetup, setUpWorkspace } from "@/lib/workspace/actions";
import { workspaceContext } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.newWorkspace");
  return { title: `${t("title")} — Writ` };
}

// Creating a workspace, on a page of its own: reached from the app's home
// when the user has none, and from the workspace menu. Platform admins,
// who set workspaces up for others, get one short form (decision 0005);
// anyone else the API lets create one is taken through the setup one
// question at a time (decision 0066), offered only the kinds the API
// lets them create; someone without a verified email is told to verify
// it, and someone who has made as many as a day allows to come back
// tomorrow (decision 0067); anyone else is told it is not
// theirs to do, and the API refuses them too. On success the action
// opens the new workspace.
export default async function NewWorkspacePage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session } = await workspaceContext(locale);
  const t = await getTranslations("App.newWorkspace");
  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);

  return (
    <div className="mx-auto max-w-2xl">
      <Link href="/app" className="inline-flex items-center gap-1.5 text-[14.5px] text-muted hover:text-ink">
        <Glyph className="size-3.5" d="M10 3.5L5.5 8 10 12.5" />
        {t("back")}
      </Link>
      <div className="mt-4">
        <PageTitle title={t("title")} description={t("body")} />
      </div>
      <div className="mt-8">
        {me.data.platform_admin ? (
          <CreateWorkspace create={createWorkspace} />
        ) : me.data.can_create_workspace ? (
          <WorkspaceSetup kinds={me.data.workspace_kinds} preview={previewSetup} create={setUpWorkspace} />
        ) : me.data.workspace_kinds.length > 0 && me.data.email === null ? (
          <NoAccess title={t("unverifiedTitle")} body={t("unverifiedBody")} />
        ) : me.data.workspace_kinds.length > 0 ? (
          <NoAccess title={t("limitTitle")} body={t("limitBody")} />
        ) : (
          <NoAccess title={t("notAllowedTitle")} body={t("notAllowedBody")} />
        )}
      </div>
    </div>
  );
}
