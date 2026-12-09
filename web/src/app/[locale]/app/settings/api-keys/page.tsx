import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { ApiKeyList, CreateApiKeyButton } from "@/components/settings/api-keys";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { keyRoles } from "@/lib/workspace/api-keys";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createApiKey, revokeApiKey } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.apiKeys");
  return { title: `${t("title")} — Writ` };
}

// The workspace's API keys, for its owners and admins (decision 0056):
// made here, shown once, and revoked here. A page at a time, newest first.
export default async function ApiKeysPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.apiKeys");
  if (!can(ws.current.role, "api_key.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const sp = await searchParams;
  const after = Array.isArray(sp.after) ? sp.after[0] : sp.after;
  const keys = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/api-keys", { params: { path: { tenant_id: ws.current.id }, query: { limit: 50, ...(after ? { cursor: after } : {}) } } }),
  );
  const kept = new URLSearchParams();
  if (after) kept.set("after", after);

  return (
    <div>
      <Link href="/app/settings" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} action={<CreateApiKeyButton roles={keyRoles(ws.current.role)} create={createApiKey} />} />
      </div>
      <p className="mt-3 text-[13px] text-muted">
        {t("workspaceId")} <code className="font-mono text-ink select-all">{ws.current.id}</code>
        {" · "}
        <Link href="/developers" className="underline underline-offset-2 hover:text-ink">
          {t("guide")}
        </Link>
      </p>
      <div className="mt-6">
        {!keys.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : (
          <ApiKeyList keys={keys.data.data} timeZone={ws.current.timeZone} revoke={revokeApiKey} />
        )}
        {keys.ok && <Pager className="mt-4" path={`/${locale}/app/settings/api-keys`} params={kept} nextCursor={keys.data.page.next_cursor} />}
      </div>
    </div>
  );
}
