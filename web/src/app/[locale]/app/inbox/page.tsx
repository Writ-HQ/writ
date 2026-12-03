import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { buttonStyles } from "@/components/app/button";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { InboxView } from "@/components/inbox/inbox-view";
import { ReconnectNotice } from "@/components/inbox/reconnect-notice";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import {
  filtersFrom,
  listQuery,
  needingReconnect,
  toThreadRow,
} from "@/lib/inbox/inbox";
import { loadAccounts } from "@/lib/inbox/server";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = {
  params: Promise<{ locale: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
};

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("inbox")} — Writ` };
}

// Messages from Facebook Pages and Instagram (decision 0024). Open or done
// and the account ride in the URL, as ids and codes only.
export default async function InboxPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.inbox");
  const accountsLink = (
    <Link href="/app/inbox/accounts" className={buttonStyles()}>
      {t("accountsLink")}
    </Link>
  );
  const title = (action?: ReactNode) => (
    <PageTitle
      title={tn("nav.inbox")}
      description={t("description")}
      action={action}
    />
  );
  if (!can(ws.current.role, "inbox.read")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title()}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const filters = filtersFrom(await searchParams);
  const [accounts, got] = await Promise.all([
    loadAccounts(ctx),
    callApi(() =>
      ws.api.GET("/v1/tenants/{tenant_id}/social-threads", {
        params: {
          path: { tenant_id: ws.current.id },
          query: listQuery(filters),
        },
      }),
    ),
  ]);
  const page = orProblem(got, ctx);
  const manage = can(ws.current.role, "social.manage");

  // Nothing connected and nothing ever received: say how to start.
  if (
    page &&
    accounts &&
    accounts.length === 0 &&
    page.data.length === 0 &&
    !filters.cursor
  ) {
    return (
      <div>
        {title()}
        <div className="mt-6">
          <EmptyState
            title={t("startTitle")}
            body={manage ? t("startBody") : t("startBodyStaff")}
            action={
              manage ? (
                <Link
                  href="/app/inbox/accounts"
                  className={buttonStyles({ variant: "primary" })}
                >
                  {t("connectFirst")}
                </Link>
              ) : undefined
            }
          />
        </div>
      </div>
    );
  }

  return (
    <div>
      {title(accountsLink)}
      <ReconnectNotice
        accounts={needingReconnect(accounts ?? [])}
        canManage={manage}
      />
      {page ? (
        <InboxView
          rows={page.data.map((th) => toThreadRow(th))}
          nextCursor={page.page.next_cursor ?? null}
          filters={filters}
          accounts={(accounts ?? []).map(({ id, name, platform }) => ({
            id,
            name,
            platform,
          }))}
          now={new Date().toISOString()}
        />
      ) : (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      )}
    </div>
  );
}
