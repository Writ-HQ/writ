import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { CreateWebhookButton } from "@/components/settings/webhooks";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { eventKey } from "@/lib/workspace/webhooks";

import { createWebhook } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.webhooks");
  return { title: `${t("title")} — Writ` };
}

// The workspace's webhook endpoints, for its owners and admins (decision
// 0059). Each opens to its details and recent deliveries.
export default async function WebhooksPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.webhooks");
  if (!can(ws.current.role, "webhook.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const sp = await searchParams;
  const after = Array.isArray(sp.after) ? sp.after[0] : sp.after;
  const hooks = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/webhooks", { params: { path: { tenant_id: ws.current.id }, query: { limit: 50, ...(after ? { cursor: after } : {}) } } }),
  );
  const kept = new URLSearchParams();
  if (after) kept.set("after", after);

  return (
    <div>
      <Link href="/app/settings" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("intro")} action={<CreateWebhookButton create={createWebhook} packs={ws.current.packs} />} />
      </div>
      <p className="mt-3 text-[13px] text-muted">
        <Link href="/developers#webhooks" className="underline underline-offset-2 hover:text-ink">
          {t("guide")}
        </Link>
      </p>
      <div className="mt-6">
        {!hooks.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : hooks.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={t("noneBody")} />
        ) : (
          <ul className="divide-y divide-line rounded-[20px] bg-white text-[13.5px] ring-1 ring-line">
            {hooks.data.data.map((h) => (
              <li key={h.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-5 py-3">
                <Link href={`/app/settings/webhooks/${h.id}`} className="min-w-0 flex-1 font-medium break-all hover:underline">
                  {h.description || h.url}
                </Link>
                <span className="text-muted">
                  {h.events.length === 1 ? t(`eventNames.${eventKey(h.events[0] ?? "")}` as Parameters<typeof t>[0]) : t("eventCount", { count: h.events.length })}
                </span>
                {h.include_personal_data && <span className="text-bad">{t("withPersonalData")}</span>}
                <span className={h.status === "paused" ? "text-muted" : ""}>{t(`statuses.${h.status}`)}</span>
              </li>
            ))}
          </ul>
        )}
        {hooks.ok && <Pager className="mt-4" path={`/${locale}/app/settings/webhooks`} params={kept} nextCursor={hooks.data.page.next_cursor} />}
      </div>
    </div>
  );
}
