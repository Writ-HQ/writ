import { getFormatter, getTranslations } from "next-intl/server";

import { Card, CardLink, Delta, Glyph } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import type { SavedList } from "@/lib/people/people";
import type { ActionResult } from "@/lib/actions/result";
import {
  change,
  checklistHref,
  taskHref,
  type CaseFigures,
  type ChecklistStep,
  type InboxFigures,
  type PeriodCount,
  type Task,
  type UpcomingPost,
} from "@/lib/today/today";
import { can, type Role } from "@/lib/workspace/roles";
import type { Workspace } from "@/lib/workspace/workspace";

import { ChecklistSwitch } from "./checklist-switch";

/** Saved lists shown on the overview; the rest are on the contacts page. */
const MAX_LISTS = 6;

/**
 * The overview: a greeting, what needs the user today, how the week's
 * casework compares with the one before, unread messages in the inbox,
 * the next scheduled posts, and their saved lists. In the app everything
 * comes from the API and a role sees only what it may read; the public
 * preview (/[locale]/preview) passes fictional data to the same component,
 * so it shows exactly what Writ shows.
 */
export async function WorkspaceOverview({
  name,
  workspace,
  role,
  today,
  lists,
  inbox,
  posts,
  checklist,
  hideChecklist,
}: {
  /** The user's first name; empty when the provider gave none. */
  name: string;
  workspace: Workspace;
  role: Role;
  /** Null when Today could not be loaded. */
  today: { tasks: Task[]; cases: CaseFigures | null } | null;
  lists: SavedList[];
  /** Unread in the inbox; null when it could not be loaded, left out when the role may not read it. */
  inbox?: InboxFigures | null;
  /** The next scheduled posts; null when they could not be loaded, left out when the role may not see them. */
  posts?: UpcomingPost[] | null;
  /** The getting-started checklist (decision 0053); left out or null when there is none. */
  checklist?: ChecklistStep[] | null;
  /** Hides the checklist; left out where it cannot be hidden (the public preview). */
  hideChecklist?: (locale: string, hidden: boolean) => Promise<ActionResult>;
}) {
  const t = await getTranslations("App.overview");
  const readsCases = can(role, "case.read");

  return (
    <div className="flex flex-col gap-6">
      {/* Writ's night gradient, as on the landing page's comparison (components/landing/compare.tsx). */}
      <section className="relative overflow-hidden rounded-[28px] bg-[linear-gradient(180deg,#3b4650_0%,#1b2229_55%,#0d0d0d_100%)] p-6 text-white sm:p-8">
        <div className="flex flex-wrap items-end justify-between gap-4">
          <div className="max-w-xl min-w-0">
            <p className="text-[14.5px] font-medium text-white/60">{workspace.name}</p>
            <h1 className="mt-2 text-[30px] leading-[1.15] font-semibold tracking-[-0.03em] sm:text-[34px]">{name ? t("title", { name }) : t("titleNoName")}</h1>
          </div>
          <div className="flex flex-wrap gap-2">
            {can(role, "person.write") && (
              <Link href="/app/contacts/new" className="press flex h-9 items-center gap-1.5 rounded-full bg-white/10 px-3.5 text-[14.5px] font-medium text-white ring-1 ring-white/15 hover:bg-white/15">
                <Glyph className="size-3.5" d="M8 3.5v9M3.5 8h9" />
                {t("addPerson")}
              </Link>
            )}
            {can(role, "case.write") && (
              <Link href="/app/casework/new" className="press flex h-9 items-center gap-1.5 rounded-full bg-white px-4 text-[14.5px] font-medium text-ink hover:bg-white/85">
                <Glyph className="size-3.5" d="M8 3.5v9M3.5 8h9" />
                {t("openCase")}
              </Link>
            )}
          </div>
        </div>
      </section>

      {checklist && checklist.length > 0 && <Checklist steps={checklist} hide={can(role, "tenant.update") ? hideChecklist : undefined} />}

      {/* Cards in a row stretch to the taller one, so rows end together and the gaps stay even. */}
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        {readsCases && (
          <Card title={t("todayTitle")} hint={t("todayHint")} action={<CardLink href="/app/casework">{t("allCases")}</CardLink>}>
            {today === null ? <Quiet>{t("loadError")}</Quiet> : <Tasks tasks={today.tasks} />}
          </Card>
        )}
        {readsCases && today?.cases && <Figures cases={today.cases} />}
        {inbox !== undefined && <Inbox inbox={inbox} />}
        {posts !== undefined && <UpNext posts={posts} timeZone={workspace.timeZone} />}
        {(lists.length > 0 || !readsCases) && (
          <Card title={t("listsTitle")} hint={readsCases ? undefined : t("listsHint")} action={lists.length > MAX_LISTS ? <CardLink href="/app/contacts">{t("allLists")}</CardLink> : undefined}>
            {lists.length === 0 ? (
              <Quiet>{t("noLists")}</Quiet>
            ) : (
              <ul className="flex flex-col divide-y divide-line">
                {lists.slice(0, MAX_LISTS).map((l) => (
                  <li key={l.id}>
                    <Link href={`/app/contacts?list=${l.id}`} className="flex items-center justify-between gap-3 py-2.5 text-[15px] hover:text-accent">
                      <span className="truncate">{l.name}</span>
                      <Glyph className="size-3 text-faint" d="M6 3.5L10.5 8 6 12.5" />
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </Card>
        )}
      </div>
    </div>
  );
}

/**
 * The getting-started checklist: each step links to where it is done and
 * ticks itself off once it is. Owners and admins may hide it for
 * everyone.
 */
async function Checklist({ steps, hide }: { steps: ChecklistStep[]; hide?: (locale: string, hidden: boolean) => Promise<ActionResult> }) {
  const t = await getTranslations("App.checklist");
  const done = steps.filter((s) => s.done).length;
  return (
    <Card title={t("title")} hint={t("hint", { done, total: steps.length })} action={hide ? <ChecklistSwitch hidden={false} save={hide} variant="quiet" /> : undefined}>
      <ol className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {steps.map((s) => (
          <li key={s.item}>
            {s.done ? (
              <div className="flex items-center gap-3 rounded-xl px-3 py-3 text-muted ring-1 ring-line">
                <span className="grid size-5 shrink-0 place-items-center rounded-full bg-good text-white" aria-hidden>
                  <Glyph className="size-3" d="M3.5 8.5l3 3 6-7" />
                </span>
                <span className="min-w-0 flex-1 text-[15px] line-through decoration-ink/25">{t(`items.${s.item}`)}</span>
                <span className="sr-only">{t("done")}</span>
              </div>
            ) : (
              <Link href={checklistHref(s.item)} className="press flex items-center gap-3 rounded-xl px-3 py-3 ring-1 ring-line transition-colors hover:bg-panel">
                <span className="size-5 shrink-0 rounded-full ring-2 ring-ink/20 ring-inset" aria-hidden />
                <span className="min-w-0 flex-1 text-[15px]">{t(`items.${s.item}`)}</span>
                <Glyph className="size-3 text-faint" d="M6 3.5L10.5 8 6 12.5" />
              </Link>
            )}
          </li>
        ))}
      </ol>
    </Card>
  );
}

async function Tasks({ tasks }: { tasks: Task[] }) {
  const t = await getTranslations("App.overview");
  if (tasks.length === 0) return <Quiet>{t("nothingToDo")}</Quiet>;
  return (
    <ul className="flex flex-col gap-2">
      {tasks.map((task) => (
        <li key={task.kind}>
          <Link href={taskHref(task.kind)} className="press flex items-center gap-3 rounded-xl px-3 py-3 ring-1 ring-line transition-colors hover:bg-panel">
            <span className={`size-2 shrink-0 rounded-full ${task.kind === "my_cases_overdue" || task.kind === "my_tasks_overdue" ? "bg-bad" : "bg-accent"}`} aria-hidden />
            <span className="min-w-0 flex-1 text-[15px]">{t(`tasks.${task.kind}`, { count: task.count })}</span>
            <Glyph className="size-3 text-faint" d="M6 3.5L10.5 8 6 12.5" />
          </Link>
        </li>
      ))}
    </ul>
  );
}

async function Figures({ cases }: { cases: CaseFigures }) {
  const t = await getTranslations("App.overview");
  const format = await getFormatter();
  const rows: { key: "opened" | "closed"; value: PeriodCount }[] = [
    { key: "opened", value: cases.opened },
    { key: "closed", value: cases.closed },
  ];
  return (
    <Card title={t("figuresTitle")} hint={t("figuresHint", { days: cases.period_days })}>
      <dl className="grid grid-cols-2 gap-px overflow-hidden rounded-2xl bg-line ring-1 ring-line">
        {rows.map((r) => (
          <div key={r.key} className="bg-white px-4 py-4">
            <dt className="text-[14px] text-muted">{t(`figures.${r.key}`)}</dt>
            <dd className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1">
              <span className="text-[26px] leading-none font-semibold tracking-[-0.02em] tabular-nums">{format.number(r.value.this_period)}</span>
              <Delta value={change(r.value)} />
            </dd>
            <dd className="mt-1.5 text-[13.5px] text-muted">{t("before", { count: r.value.last_period })}</dd>
          </div>
        ))}
      </dl>
    </Card>
  );
}

async function Inbox({ inbox }: { inbox: InboxFigures | null }) {
  const t = await getTranslations("App.overview");
  const format = await getFormatter();
  return (
    <Card title={t("inboxTitle")} hint={t("inboxHint")} action={<CardLink href="/app/inbox">{t("openInbox")}</CardLink>}>
      {inbox === null ? (
        <Quiet>{t("inboxError")}</Quiet>
      ) : inbox.unread === 0 ? (
        <Quiet>{t("inboxClear")}</Quiet>
      ) : (
        <Link href="/app/inbox?unread=1" className="press flex items-center gap-4 rounded-xl px-3 py-3 ring-1 ring-line transition-colors hover:bg-panel">
          <span className="text-[26px] leading-none font-semibold tracking-[-0.02em] tabular-nums">{format.number(inbox.unread)}</span>
          <span className="min-w-0 flex-1 text-[15px]">
            <span className="block">{t("unread", { count: inbox.unread })}</span>
            <span className="block text-[14px] text-muted">{t("unreadSplit", { messages: inbox.messages, comments: inbox.comments })}</span>
          </span>
          <Glyph className="size-3 text-faint" d="M6 3.5L10.5 8 6 12.5" />
        </Link>
      )}
    </Card>
  );
}

async function UpNext({ posts, timeZone }: { posts: UpcomingPost[] | null; timeZone: string }) {
  const t = await getTranslations("App.overview");
  const format = await getFormatter();
  return (
    <Card title={t("postsTitle")} hint={t("postsHint")} action={<CardLink href="/app/posts?status=scheduled">{t("allPosts")}</CardLink>}>
      {posts === null ? (
        <Quiet>{t("postsError")}</Quiet>
      ) : posts.length === 0 ? (
        <Quiet>{t("noPosts")}</Quiet>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {posts.map((p) => (
            <li key={p.id}>
              <Link href={`/app/posts/${p.id}`} className="flex flex-col gap-0.5 py-2.5 hover:text-accent">
                <span className="text-[14px] text-muted">
                  {p.at
                    ? format.dateTime(new Date(p.at), { weekday: "short", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", timeZone })
                    : t("goingOut")}
                  {" · "}
                  {p.account ? t("postAccount", { account: p.account, platform: p.platform }) : t(`platforms.${p.platform}`)}
                </span>
                <span className="line-clamp-2 text-[15px]">{p.text}</span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Quiet({ children }: { children: React.ReactNode }) {
  return <p className="text-[15px] text-muted">{children}</p>;
}
