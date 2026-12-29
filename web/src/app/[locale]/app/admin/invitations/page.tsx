import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { InviteToWrit, RevokeWritInvitation } from "@/components/admin/writ-invitations";
import { Pager } from "@/components/app/pager";
import { EmptyState, LoadError } from "@/components/app/states";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME } from "@/lib/admin/admin";
import { invitationState } from "@/lib/admin/invitations";
import { callApi } from "@/lib/api/call";
import { redirectForProblem } from "@/lib/auth/server";
import { LIST_PAGE } from "@/lib/paging";
import { workspaceContext } from "@/lib/workspace/server";

import { inviteToWrit, revokeInvitationToWrit } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.admin.tabs");
  return { title: `${t("invitations")} | Writ` };
}

// Inviting people to Writ while sign-up is closed (decision 0105): each
// may create an account and one workspace of their own. Newest first,
// with where each stands.
export default async function AdminInvitationsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.admin.invitations");
  const raw = (await searchParams).after;
  const after = Array.isArray(raw) ? raw[0] : raw;
  const got = await callApi(() => api.GET("/v1/admin/invitations", { params: { query: { limit: LIST_PAGE, ...(after ? { cursor: after } : {}) } } }));
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);
  const kept = new URLSearchParams();
  if (after) kept.set("after", after);

  return (
    <div>
      <p className="max-w-2xl text-[15.5px] leading-[1.55] text-muted">{t("description")}</p>
      <div className="mt-5">
        <InviteToWrit invite={inviteToWrit} />
      </div>
      <div className="mt-5">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : got.data.data.length === 0 ? (
          <EmptyState title={t("none")} body={t("noneBody")} />
        ) : (
          <ul className="divide-y divide-line rounded-[20px] bg-white text-[15px] ring-1 ring-line">
            {got.data.data.map((i) => (
              <li key={i.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
                <div className="min-w-0 flex-1">
                  <p className="font-medium break-all">{i.email}</p>
                  <p className="mt-0.5 text-[14.5px] text-muted">
                    {t(`states.${invitationState(i)}`)}
                    {i.workspace && `: ${i.workspace.name}`}
                    {" · "}
                    {i.status === "open" ? t("until", { date: when(i.expires_at) }) : t("on", { date: when(i.created_at) })}
                  </p>
                </div>
                {i.status === "open" && <RevokeWritInvitation id={i.id} email={i.email} revoke={revokeInvitationToWrit} />}
              </li>
            ))}
          </ul>
        )}
        {got.ok && <Pager className="mt-4" path={`/${locale}/app/admin/invitations`} params={kept} nextCursor={got.data.page.next_cursor} />}
      </div>
    </div>
  );
}
