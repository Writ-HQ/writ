import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { actionKey, areas, entityHref, isArea } from "@/lib/audit/audit";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.activity");
  return { title: `${t("title")} | Writ` };
}

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

// The workspace's audit log, for its owners (decision 0043): who did what
// and when, newest first, filtered by who or by what kind of thing, a page
// at a time. The cursor and filters ride in the URL; they hold ids only.
export default async function ActivityPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.activity");
  if (!can(ws.current.role, "audit.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const sp = await searchParams;
  const actor = one(sp.who);
  const area = one(sp.area);
  const after = one(sp.after);
  const query = {
    limit: LIST_PAGE,
    ...(actor && isId(actor) ? { actor_id: actor } : {}),
    ...(isArea(area) ? { entity_type: area } : {}),
    ...(after ? { cursor: after } : {}),
  };
  const tenant = { tenant_id: ws.current.id };
  const [events, members] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/audit-events", { params: { path: tenant, query } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/members", { params: { path: tenant, query: { limit: 100 } } })),
  ]);
  const format = await getFormatter();
  const kept = new URLSearchParams();
  if (query.actor_id) kept.set("who", query.actor_id);
  if (query.entity_type) kept.set("area", query.entity_type);
  if (after) kept.set("after", after);

  return (
    <div>
      <Link href="/app/settings" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} />
      </div>

      <form method="get" className="mt-6 flex flex-wrap items-end gap-3 text-[15px]">
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("who")}</span>
          <select name="who" defaultValue={query.actor_id ?? ""} className="h-9 rounded-lg bg-white px-2 ring-1 ring-line">
            <option value="">{t("anyone")}</option>
            {members.ok &&
              members.data.data.map((m) => (
                <option key={m.user_id} value={m.user_id}>
                  {m.display_name || m.email || t("formerMember")}
                </option>
              ))}
          </select>
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-muted">{t("about")}</span>
          <select name="area" defaultValue={query.entity_type ?? ""} className="h-9 rounded-lg bg-white px-2 ring-1 ring-line">
            <option value="">{t("anything")}</option>
            {areas.map((a) => (
              <option key={a} value={a}>
                {t(`areas.${a}`)}
              </option>
            ))}
          </select>
        </label>
        <button type="submit" className={buttonStyles({})}>
          {t("filter")}
        </button>
      </form>

      <div className="mt-5">
        {!events.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : events.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={t("noneBody")} />
        ) : (
          <ol className="divide-y divide-line rounded-[20px] bg-white text-[15px] ring-1 ring-line">
            {events.data.data.map((e) => {
              const key = actionKey(e.action);
              const href = entityHref(e.entity_type, e.entity_id);
              return (
                <li key={e.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-5 py-3">
                  <time dateTime={e.created_at} className="w-44 shrink-0 text-muted tabular-nums">
                    {format.dateTime(new Date(e.created_at), { dateStyle: "medium", timeStyle: "short", timeZone: ws.current.timeZone })}
                  </time>
                  <span className="min-w-0 flex-1">
                    <span className="font-medium">{e.actor ? e.actor.display_name || t("formerMember") : t("writ")}</span>{" "}
                    {key ? t(`actions.${key}` as Parameters<typeof t>[0]) : <code className="text-[14px]">{e.action}</code>}
                  </span>
                  {href && (
                    <Link href={href} className="text-[14.5px] underline-offset-2 hover:underline">
                      {t("open")}
                    </Link>
                  )}
                </li>
              );
            })}
          </ol>
        )}
        {events.ok && <Pager className="mt-4" path={`/${locale}/app/settings/activity`} params={kept} nextCursor={events.data.page.next_cursor} />}
      </div>
    </div>
  );
}
