import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { AutoRepliesForm } from "@/components/inbox/auto-replies-form";
import { AccountLabel } from "@/components/inbox/platform";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { loadAccounts, loadAutoReplies } from "@/lib/inbox/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { saveAutoReplies } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.replies");
  return { title: `${t("title")} — Writ` };
}

// Auto-replies on each connected Page and Instagram account (decision
// 0041). Everyone who reads the inbox sees them; owners and admins change
// them (social.manage).
export default async function RepliesPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.replies");
  if (!can(ws.current.role, "inbox.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const manage = can(ws.current.role, "social.manage");
  const accounts = await loadAccounts(ctx);
  const connected = (accounts ?? []).filter((a) => a.status === "connected");
  const settings = await Promise.all(connected.map((a) => loadAutoReplies(ctx, a.id)));

  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />
      <div className="mt-6 flex max-w-3xl flex-col gap-5">
        {accounts === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : connected.length === 0 ? (
          <Card>
            <div className="flex flex-col gap-3 text-[14px]">
              <p>{t("none")}</p>
              <div>
                <Link href="/app/inbox/accounts" className="text-[13.5px] font-medium underline underline-offset-2">
                  {t("toAccounts")}
                </Link>
              </div>
            </div>
          </Card>
        ) : (
          connected.map((a, i) => {
            const saved = settings[i];
            return (
              <Card key={a.id} title={a.name} action={<AccountLabel platform={a.platform} name={null} />}>
                {saved ? (
                  <AutoRepliesForm locale={locale} saved={saved} canManage={manage} save={saveAutoReplies} />
                ) : (
                  <p className="text-[14px] text-bad">{t("loadError")}</p>
                )}
              </Card>
            );
          })
        )}
        {connected.length > 0 && <p className="text-[12.5px] leading-[1.5] text-muted">{t("rules")}</p>}
        {!manage && connected.length > 0 && <p className="text-[13.5px] text-muted">{t("askManager")}</p>}
      </div>
    </div>
  );
}
