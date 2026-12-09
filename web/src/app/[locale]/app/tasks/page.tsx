import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { TaskList } from "@/components/tasks/task-list";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { cn } from "@/lib/cn";
import { orProblem } from "@/lib/people/server";
import { loadTaskTeam } from "@/lib/tasks/server";
import { dues, filtersFrom, listQuery, views, type TaskFilters } from "@/lib/tasks/tasks";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";

import { addTask, changeTask, deleteTask } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("tasks")} — Writ` };
}

/** A link to the list with one filter changed, back on its first page. */
function hrefWith(f: TaskFilters, change: Partial<TaskFilters>): string {
  const next = { ...f, ...change };
  const q = new URLSearchParams();
  if (next.view !== "mine") q.set("view", next.view);
  if (next.due && next.view !== "done") q.set("due", next.due);
  const s = q.toString();
  return s ? `/app/tasks?${s}` : "/app/tasks";
}

// The team's tasks (decision 0055): the caller's open ones first, or
// everyone's, no one's, or those done. Filters ride in the URL as codes.
export default async function TasksPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.tasks");
  const title = <PageTitle title={tn("nav.tasks")} description={tn("about.tasks")} />;
  if (!can(ws.current.role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const query = await searchParams;
  const filters = filtersFrom(query);
  const me = await getMe(ws.session);
  if (!me.ok) redirectForProblem(me.problem, ws.session, locale);
  const [team, got] = await Promise.all([
    loadTaskTeam(ctx),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/tasks", { params: { path: { tenant_id: ws.current.id }, query: listQuery(filters) } })),
  ]);
  const page = orProblem(got, ctx);
  const kept = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) if (typeof v === "string" && ["view", "due", "after"].includes(k)) kept.set(k, v);

  return (
    <div>
      {title}
      <div className="mt-6 flex flex-wrap items-center gap-x-4 gap-y-2">
        <nav aria-label={t("viewLabel")} className="flex flex-wrap gap-1.5">
          {views.map((v) => (
            <Chip key={v} on={filters.view === v} href={hrefWith(filters, { view: v })}>
              {t(`views.${v}`)}
            </Chip>
          ))}
        </nav>
        {filters.view !== "done" && (
          <nav aria-label={t("dueLabel")} className="flex flex-wrap gap-1.5">
            <Chip on={filters.due === null} href={hrefWith(filters, { due: null })}>
              {t("dues.any")}
            </Chip>
            {dues.map((d) => (
              <Chip key={d} on={filters.due === d} href={hrefWith(filters, { due: d })}>
                {t(`dues.${d}`)}
              </Chip>
            ))}
          </nav>
        )}
      </div>
      <Card className="mt-4">
        {page ? (
          <TaskList
            tasks={page.data}
            team={team}
            me={me.data.id}
            today={todayIn(ws.current.timeZone)}
            canWrite={can(ws.current.role, "person.write")}
            empty={filters.due || filters.view !== "mine" ? t("noneFiltered") : t("none")}
            actions={{ add: addTask, change: changeTask, remove: deleteTask }}
          />
        ) : (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        )}
      </Card>
      {page && <Pager className="mt-4" path={`/${locale}/app/tasks`} params={kept} nextCursor={page.page.next_cursor} />}
    </div>
  );
}

function Chip({ on, href, children }: { on: boolean; href: string; children: React.ReactNode }) {
  return (
    <Link
      href={href}
      aria-current={on ? "page" : undefined}
      className={cn("flex h-7 items-center rounded-full px-3 text-[12.5px] font-medium ring-1 ring-line", on ? "bg-ink text-white ring-ink" : "text-ink/75 hover:bg-panel")}
    >
      {children}
    </Link>
  );
}
