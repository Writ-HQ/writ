"use client";

import { useFormatter, useTimeZone, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";
import { useMemo } from "react";

import { buttonStyles } from "@/components/app/button";
import { columnsFor, DataTable } from "@/components/app/data-table";
import { Select } from "@/components/app/field";
import { Pager } from "@/components/app/pager";
import { Link, useRouter } from "@/i18n/navigation";
import { cn } from "@/lib/cn";
import { statuses, type Case, type CaseFilters, type Teammate, type Topic } from "@/lib/cases/cases";
import { fullName } from "@/lib/people/people";
import { DEFAULT_TIME_ZONE, todayIn } from "@/lib/workspace/time-zone";

import { AttentionDot, StatusBadge } from "./status";

const helper = columnsFor<Case>();

/** The cases list: filters above (in the URL), the table, and paging. */
export function CasesView({
  cases,
  nextCursor,
  filters,
  topics,
  team,
  canOpen,
  canManageTopics,
}: {
  cases: Case[];
  nextCursor: string | null;
  filters: CaseFilters;
  topics: Topic[];
  team: Teammate[];
  /** Whether the role may open new cases (case.write). */
  canOpen: boolean;
  /** Whether the role may manage topics (topic.manage), which is done in Settings. */
  canManageTopics: boolean;
}) {
  const t = useTranslations("App.casework");
  const format = useFormatter();
  const router = useRouter();
  const fullPath = useFullPathname();
  const params = useSearchParams();
  // Late is decided on the workspace's clock, as the API decides it.
  const today = todayIn(useTimeZone() ?? DEFAULT_TIME_ZONE);

  const columns = useMemo(
    () =>
      helper.columns([
        helper.accessor("number", {
          header: () => t("columns.number"),
          cell: ({ row }) => (
            <Link href={`/app/casework/${row.original.id}`} className="flex items-center gap-2 font-medium tabular-nums underline-offset-2 hover:underline">
              #{row.original.number}
              {row.original.needs_attention && <AttentionDot label={t("attention")} />}
            </Link>
          ),
        }),
        helper.accessor("summary", {
          header: () => t("columns.summary"),
          cell: ({ row }) => (
            <Link href={`/app/casework/${row.original.id}`} className="line-clamp-2 min-w-[12rem] underline-offset-2 hover:underline">
              {row.original.summary}
            </Link>
          ),
        }),
        helper.display({
          id: "person",
          header: () => t("columns.person"),
          cell: ({ row }) => {
            const p = row.original.person;
            return <span className={cn("whitespace-nowrap", p.deleted && "text-muted line-through")}>{fullName(p) ?? t("unnamed")}</span>;
          },
        }),
        helper.display({ id: "topic", header: () => t("columns.topic"), cell: ({ row }) => <span className="text-ink/75">{row.original.topic?.name ?? ""}</span> }),
        helper.display({
          id: "assignee",
          header: () => t("columns.assignee"),
          cell: ({ row }) => <span className="whitespace-nowrap text-ink/75">{row.original.assignee ? row.original.assignee.display_name || t("formerMember") : t("unassigned")}</span>,
        }),
        helper.accessor("due_on", {
          header: () => t("columns.due"),
          cell: ({ row }) => {
            const due = row.original.due_on;
            if (!due) return null;
            const late = row.original.status !== "closed" && due < today;
            return (
              <span className={cn("whitespace-nowrap", late ? "font-medium text-bad" : "text-ink/75")}>
                {format.dateTime(new Date(`${due}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" })}
              </span>
            );
          },
        }),
        helper.accessor("status", { header: () => t("columns.status"), cell: ({ getValue }) => <StatusBadge status={getValue()} /> }),
      ]),
    [t, format, today],
  );

  const setFilter = (key: "status" | "topic" | "assignee" | "attention", value: string | null) => {
    const next = new URLSearchParams(params);
    next.delete("after");
    if (value) next.set(key, value);
    else next.delete(key);
    const q = next.toString();
    router.push(q ? `/app/casework?${q}` : "/app/casework");
  };
  const filtered = filters.status !== "active" || filters.topicId || filters.assignee || filters.attention;

  return (
    <div className="mt-6">
      <div className="flex flex-wrap items-center gap-2">
        <Select aria-label={t("statusFilter")} value={filters.status} onChange={(e) => setFilter("status", e.target.value === "active" ? null : e.target.value)} className="w-auto min-w-[9rem]">
          <option value="active">{t("statusActive")}</option>
          {statuses.map((s) => (
            <option key={s} value={s}>
              {t(`statusOnly.${s}`)}
            </option>
          ))}
          <option value="all">{t("statusAll")}</option>
        </Select>
        <Select aria-label={t("assigneeFilter")} value={filters.assignee ?? ""} onChange={(e) => setFilter("assignee", e.target.value || null)} className="w-auto min-w-[9rem]">
          <option value="">{t("anyone")}</option>
          <option value="me">{t("mine")}</option>
          <option value="none">{t("unassigned")}</option>
          {team.map((m) => (
            <option key={m.id} value={m.id}>
              {m.name}
            </option>
          ))}
        </Select>
        {topics.length > 0 && (
          <Select aria-label={t("topicFilter")} value={filters.topicId ?? ""} onChange={(e) => setFilter("topic", e.target.value || null)} className="w-auto min-w-[9rem]">
            <option value="">{t("allTopics")}</option>
            {topics.map((tp) => (
              <option key={tp.id} value={tp.id}>
                {tp.name}
              </option>
            ))}
          </Select>
        )}
        <label className="flex h-9 cursor-pointer items-center gap-2 rounded-lg px-2 text-[13.5px] text-ink/75 hover:bg-ink/[0.04]">
          <input type="checkbox" checked={filters.attention} onChange={(e) => setFilter("attention", e.target.checked ? "1" : null)} className="accent-ink" />
          {t("attentionOnly")}
        </label>
        <div className="ml-auto flex gap-2">
          {canManageTopics && (
            <Link href="/app/settings#topics" className={buttonStyles()}>
              {t("topics")}
            </Link>
          )}
          {canOpen && (
            <Link href="/app/casework/new" className={buttonStyles({ variant: "primary" })}>
              {t("open")}
            </Link>
          )}
        </div>
      </div>

      <DataTable className="mt-4" columns={columns} data={cases} label={t("tableLabel")} empty={filtered ? t("noneFiltered") : t("empty")} />
      <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
    </div>
  );
}
