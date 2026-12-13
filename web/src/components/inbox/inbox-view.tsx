"use client";

import { useFormatter, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";

import { Select } from "@/components/app/field";
import { Pager } from "@/components/app/pager";
import { Segmented } from "@/components/dashboard/kit";
import { Link, useRouter } from "@/i18n/navigation";
import { cn } from "@/lib/cn";
import { threadName, type InboxFilters, type KindFilter, type SocialAccount, type ThreadRow, type ThreadStatus } from "@/lib/inbox/inbox";

import { AccountLabel } from "./platform";

/** The inbox: open or done (in the URL), the conversations, newest activity first, and paging. */
export function InboxView({
  rows,
  nextCursor,
  filters,
  accounts,
  now,
}: {
  rows: ThreadRow[];
  nextCursor: string | null;
  filters: InboxFilters;
  accounts: Pick<SocialAccount, "id" | "name" | "platform">[];
  /** The server's time when the page was made, so server and browser show the same "5 minutes ago". */
  now: string;
}) {
  const t = useTranslations("App.inbox");
  const router = useRouter();
  const fullPath = useFullPathname();
  const params = useSearchParams();

  const setFilter = (key: "kind" | "status" | "account" | "unread", value: string | null) => {
    const next = new URLSearchParams(params);
    next.delete("after");
    if (value) next.set(key, value);
    else next.delete(key);
    const q = next.toString();
    router.push(q ? `/app/inbox?${q}` : "/app/inbox");
  };

  return (
    <div className="mt-6">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented<KindFilter>
          label={t("kindFilter")}
          value={filters.kind}
          options={[
            { key: "all", label: t("kind.all") },
            { key: "messages", label: t("kind.messages") },
            { key: "comments", label: t("kind.comments") },
          ]}
          onChange={(v) => setFilter("kind", v === "all" ? null : v)}
        />
        <Segmented<ThreadStatus>
          label={t("statusFilter")}
          value={filters.status}
          options={[
            { key: "open", label: t("statusOnly.open") },
            { key: "done", label: t("statusOnly.done") },
          ]}
          onChange={(v) => setFilter("status", v === "open" ? null : v)}
        />
        <button
          type="button"
          aria-pressed={filters.unread}
          onClick={() => setFilter("unread", filters.unread ? null : "1")}
          className={cn(
            "rounded-full px-3 py-1.5 text-[14.5px] font-medium ring-1 transition-colors",
            filters.unread ? "bg-accent-soft text-accent-deep ring-accent-bright/60" : "bg-white text-ink/65 ring-line hover:text-ink",
          )}
        >
          {t("unreadOnly")}
        </button>
        {accounts.length > 1 && (
          <Select aria-label={t("accountFilter")} value={filters.accountId ?? ""} onChange={(e) => setFilter("account", e.target.value || null)} className="w-auto min-w-[12rem]">
            <option value="">{t("allAccounts")}</option>
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {`${a.name} (${t(`platforms.${a.platform}`)})`}
              </option>
            ))}
          </Select>
        )}
      </div>

      {rows.length === 0 ? (
        <p className="mt-4 rounded-[20px] bg-white px-6 py-12 text-center text-[15.5px] text-muted ring-1 ring-line">
          {filters.unread
            ? t("noneUnread")
            : filters.status === "done"
              ? t("noneDone")
              : filters.accountId
                ? t("noneForAccount")
                : filters.kind === "comments"
                  ? t("noneComments")
                  : t("noneOpen")}
        </p>
      ) : (
        <ul role="list" aria-label={t("listLabel")} className="mt-4 flex flex-col divide-y divide-line overflow-hidden rounded-[20px] bg-white ring-1 ring-line">
          {rows.map((r) => (
            <ThreadItem key={r.id} row={r} now={now} />
          ))}
        </ul>
      )}
      <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
    </div>
  );
}

function ThreadItem({ row, now }: { row: ThreadRow; now: string }) {
  const t = useTranslations("App.inbox");
  const format = useFormatter();
  const who = threadName(row) ?? t(`someoneOn.${row.platform}`);
  return (
    <li>
      <Link href={`/app/inbox/${row.id}`} className="flex gap-3 px-5 py-4 transition-colors hover:bg-panel">
        <span className="mt-1.5 flex w-2.5 shrink-0 justify-center">
          {row.unread && <span role="img" aria-label={t("unread")} title={t("unread")} className="size-2.5 rounded-full bg-accent" />}
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-baseline justify-between gap-x-3">
            <span className={cn("truncate text-[16.5px]", row.unread ? "font-semibold" : "font-medium")}>{who}</span>
            <time dateTime={row.lastMessageAt} className="shrink-0 text-[14px] text-muted tabular-nums">
              {format.relativeTime(new Date(row.lastMessageAt), new Date(now))}
            </time>
          </span>
          <span className={cn("mt-0.5 line-clamp-1 text-[15.5px]", row.unread ? "text-ink" : "text-ink/70")}>{row.preview ?? t("noText")}</span>
          <span className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[14px] text-muted">
            <AccountLabel platform={row.platform} name={row.accountName} />
            {row.kind === "comments" && (
              <span className="inline-flex items-center gap-1">
                <span aria-hidden="true">·</span>
                {t("commentBadge")}
              </span>
            )}
            {row.person ? (
              <span className={cn("inline-flex items-center gap-1", row.person.deleted && "line-through")}>
                <span aria-hidden="true">·</span>
                {t("linkedTo", { name: row.person.name ?? t("unnamed") })}
              </span>
            ) : (
              <span className="inline-flex items-center gap-1">
                <span aria-hidden="true">·</span>
                {t("notLinked")}
              </span>
            )}
          </span>
        </span>
      </Link>
    </li>
  );
}
