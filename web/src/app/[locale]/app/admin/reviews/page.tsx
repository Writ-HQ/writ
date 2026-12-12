import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { ReviewDecision } from "@/components/app/mailing-review";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { routing } from "@/i18n/routing";
import { ADMIN_TIME } from "@/lib/admin/admin";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { approveReview, refuseReview } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.reviews");
  return { title: `${t("title")} — Writ` };
}

// Mailings waiting for review (decision 0067), a tab of the admin panel
// (decision 0075): a trial workspace's first mailing to more than 500
// people, for a platform admin to approve or refuse. The reviewer sees the
// sender details, the text and how many it would go to, never who. Not
// part of any workspace, so it needs none; the API refuses anyone who is
// not a platform admin.
export default async function ReviewsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, api } = await workspaceContext(locale);
  const t = await getTranslations("App.reviews");
  const tk = await getTranslations("App.newWorkspace.kinds");
  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);
  if (!me.data.platform_admin) return <NoAccess title={t("notAllowedTitle")} body={t("notAllowedBody")} />;

  const got = await callApi(() => api.GET("/v1/admin/mailing-reviews"));
  // A session problem goes to sign in again; any other leaves the page to say it failed.
  if (!got.ok && got.problem !== "failed" && got.problem !== "unavailable") redirectForProblem(got.problem, session, locale);
  const format = await getFormatter();
  // Platform admins work across Canada's time zones: say which clock.
  const when = (iso: string) => format.dateTime(new Date(iso), ADMIN_TIME);

  return (
    <div className="max-w-3xl">
      <p className="max-w-2xl text-[14px] leading-[1.55] text-muted">{t("description")}</p>
      <div className="mt-5 flex flex-col gap-5">
        {!got.ok ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : got.data.data.length === 0 ? (
          <EmptyState title={t("emptyTitle")} body={t("emptyBody")} />
        ) : (
          got.data.data.map((r) => (
            <Card key={r.mailing_id} title={r.tenant_name} hint={`${tk(r.tenant_kind)} · ${t("requested", { date: when(r.requested_at) })}`}>
              <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-[13.5px]">
                <dt className="text-muted">{t("audience")}</dt>
                <dd className="font-medium">{t("people", { count: r.recipient_count })}</dd>
                <dt className="text-muted">{t("from")}</dt>
                <dd>{r.from_name}</dd>
                <dt className="text-muted">{t("replyTo")}</dt>
                <dd className="break-all">{r.reply_to}</dd>
              </dl>
              {(["en", "fr"] as const).map((l) => {
                const c = r[l];
                if (!c) return null;
                return (
                  <section key={l} className="mt-4 rounded-xl bg-panel px-4 py-3">
                    <h3 className="text-[12px] font-medium text-muted">{t(`lang.${l}`)}</h3>
                    <p className="mt-1 text-[14px] font-semibold">{c.subject}</p>
                    <p className="mt-2 max-h-72 overflow-y-auto text-[13.5px] leading-[1.55] whitespace-pre-line text-ink/85">{c.body}</p>
                  </section>
                );
              })}
              <div className="mt-4">
                <ReviewDecision tenantId={r.tenant_id} mailingId={r.mailing_id} name={r.tenant_name} approve={approveReview} refuse={refuseReview} />
              </div>
            </Card>
          ))
        )}
      </div>
    </div>
  );
}
