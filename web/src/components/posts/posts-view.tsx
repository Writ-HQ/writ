"use client";

import { useFormatter, useTimeZone, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { EmptyState } from "@/components/app/states";
import { Pager } from "@/components/app/pager";
import { Segmented } from "@/components/dashboard/kit";
import { Link, useRouter } from "@/i18n/navigation";
import { filters, stateOf, type Post, type PostFilter, type SocialAccount } from "@/lib/posts/posts";
import { postTimeFormat } from "@/lib/posts/time";
import { DEFAULT_TIME_ZONE } from "@/lib/workspace/time-zone";

import { PlatformMark, PostStateBadge } from "./status";

/** The posts list: a tab per state (in the URL), the posts, and paging. */
export function PostsView({
  posts,
  nextCursor,
  filter,
  accounts,
  canPost,
}: {
  posts: Post[];
  nextCursor: string | null;
  filter: PostFilter;
  accounts: SocialAccount[];
  /** Whether there is a connected Facebook Page to write one for. */
  canPost: boolean;
}) {
  const t = useTranslations("App.posts");
  const format = useFormatter();
  const router = useRouter();
  const fullPath = useFullPathname();
  const params = useSearchParams();
  const byId = new Map(accounts.map((a) => [a.id, a]));
  const zone = useTimeZone() ?? DEFAULT_TIME_ZONE;
  const when = (iso: string) => format.dateTime(new Date(iso), postTimeFormat(zone));

  const setFilter = (value: PostFilter) => {
    const next = new URLSearchParams(params);
    next.delete("after");
    if (value === "all") next.delete("status");
    else next.set("status", value);
    const q = next.toString();
    router.push(q ? `/app/posts?${q}` : "/app/posts");
  };

  const line = (p: Post) => {
    if (stateOf(p) === "sent_back" && p.sent_back_by) return t("line.sentBack", { who: p.sent_back_by.display_name || t("formerMember") });
    switch (p.status) {
      case "published":
        return p.published_at ? t("line.published", { when: when(p.published_at) }) : t("state.published");
      case "publishing":
        return t("line.publishing");
      case "failed":
        return t(`failure.${p.failure ?? "unknown"}`);
      case "scheduled":
        return p.scheduled_for ? t("line.scheduled", { when: when(p.scheduled_for) }) : t("line.scheduledNow");
      default:
        return p.scheduled_for ? t("line.planned", { when: when(p.scheduled_for) }) : t("line.whenApproved");
    }
  };

  return (
    <div className="mt-6">
      <div className="flex flex-wrap items-center gap-3">
        <div className="overflow-x-auto">
          <Segmented label={t("filterLabel")} value={filter} options={filters.map((f) => ({ key: f, label: t(`filter.${f}`) }))} onChange={setFilter} />
        </div>
        {canPost && (
          <Link href="/app/posts/new" className={buttonStyles({ variant: "primary", className: "ml-auto" })}>
            {t("write")}
          </Link>
        )}
      </div>

      {posts.length === 0 ? (
        <EmptyState className="mt-4" title={filter === "all" ? t("empty") : t("noneFiltered")} body={filter === "all" ? t("emptyBody") : undefined} />
      ) : (
        <ul aria-label={t("listLabel")} className="mt-4 flex flex-col divide-y divide-line overflow-hidden rounded-[20px] bg-white ring-1 ring-line/80">
          {posts.map((p) => {
            const account = byId.get(p.account_id);
            return (
              <li key={p.id}>
                <Link href={`/app/posts/${p.id}`} className="flex flex-col gap-1.5 px-5 py-4 transition-colors hover:bg-panel sm:flex-row sm:items-start sm:gap-4">
                  <div className="min-w-0 flex-1">
                    <p className="flex items-center gap-2 text-[12.5px] text-muted">
                      <PlatformMark platform={p.platform} />
                      <span className="truncate">{account?.name ?? t("unknownPage")}</span>
                      {account?.status === "disconnected" && <span className="text-bad">· {t("disconnected")}</span>}
                    </p>
                    <p className="mt-1 line-clamp-2 text-[14px] leading-[1.5] whitespace-pre-line">{p.text}</p>
                    <p className="mt-1 text-[12.5px] text-muted">{line(p)}</p>
                  </div>
                  <PostStateBadge state={stateOf(p)} />
                </Link>
              </li>
            );
          })}
        </ul>
      )}
      <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
    </div>
  );
}
