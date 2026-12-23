import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { AccountsList, ConnectAccounts } from "@/components/inbox/accounts-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { readAuthConfig } from "@/lib/auth/config";
import { instagramOffered, readMetaConnect } from "@/lib/inbox/inbox";
import { loadAccounts } from "@/lib/inbox/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { disconnectAccount, startConnect } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.inbox.accounts");
  return { title: `${t("title")} | Writ` };
}

// The Facebook Pages and Instagram accounts whose messages come to this
// workspace. Everyone who reads the inbox sees them; owners and admins
// connect and disconnect them (social.manage).
export default async function AccountsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.inbox");
  if (!can(ws.current.role, "inbox.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const accounts = await loadAccounts(ctx);
  const manage = can(ws.current.role, "social.manage");
  // Signing in with Meta needs this site's address too, for the way back.
  const mode = readAuthConfig().ok ? readMetaConnect(process.env).mode : "off";

  return (
    <div>
      <Link href="/app/inbox" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("thread.back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("accounts.title")} description={t("accounts.description")} />
      </div>
      <div className="mt-6 flex flex-col gap-5">
        {accounts === null ? (
          <LoadError title={t("accounts.loadError")} body={t("loadErrorBody")} />
        ) : (
          <Card title={t("accounts.listTitle")}>
            <AccountsList accounts={accounts} canManage={manage} disconnect={disconnectAccount} />
          </Card>
        )}
        {manage ? (
          <Card title={t("connect.title")}>
            <ConnectAccounts mode={mode} instagram={instagramOffered(process.env)} start={startConnect} />
          </Card>
        ) : (
          <p className="text-[15px] text-muted">{t("accounts.askManager")}</p>
        )}
      </div>
    </div>
  );
}
