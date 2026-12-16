import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { MailSettingsPanel } from "@/components/email/mail-settings";
import { MailingsView } from "@/components/email/mailings-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { cursorFrom, listQuery } from "@/lib/email/email";
import { loadMailSettings } from "@/lib/email/server";
import { loadLists, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { saveMailSettings } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("email")} | Writ` };
}

// The workspace's mailings, newest first, and who its email is from (the
// mail settings), which nothing can be sent without.
export default async function EmailPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.email");
  const role = ws.current.role;
  if (!can(role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        <PageTitle title={tn("nav.email")} description={tn("about.email")} />
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const cursor = cursorFrom(await searchParams);
  const [settings, lists, got] = await Promise.all([
    loadMailSettings(ctx),
    loadLists(ctx),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/mailings", { params: { path: { tenant_id: ws.current.id }, query: listQuery(cursor) } })),
  ]);
  const page = orProblem(got, ctx);
  const manage = can(role, "mail_settings.manage");

  return (
    <div>
      <PageTitle
        title={tn("nav.email")}
        description={tn("about.email")}
        action={
          <div className="flex gap-2">
            <Link href="/app/email/templates" className={buttonStyles({ variant: "secondary" })}>
              {t("templates.title")}
            </Link>
            <Link href="/app/email/new" className={buttonStyles({ variant: "primary" })}>
              {t("new")}
            </Link>
          </div>
        }
      />

      {settings && !settings.configured && (
        <div role="note" className="mt-6 rounded-[20px] bg-warning/10 px-5 py-4 text-[15px] leading-[1.55]">
          <p className="font-semibold">{t("notReady.title")}</p>
          <p className="mt-0.5 text-ink/80">
            {manage ? (
              <>
                {t("notReady.manager")}{" "}
                <a href="#sender" className="font-medium underline underline-offset-2">
                  {t("notReady.link")}
                </a>
              </>
            ) : (
              t("notReady.staff")
            )}
          </p>
        </div>
      )}

      <div className="mt-6">
        {page ? (
          <MailingsView mailings={page.data} nextCursor={page.page.next_cursor ?? null} lists={lists} />
        ) : (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        )}
      </div>

      {manage && (
        <div className="mt-8">
          <Card title={t("automatic.title")} hint={t("automatic.intro")}>
            <Link href="/app/email/automatic" className={buttonStyles({ variant: "primary" })}>
              {t("automatic.open")}
            </Link>
          </Card>
        </div>
      )}

      <div className="mt-8">
        <Card title={t("sendingDomain.title")} hint={t("sendingDomain.cardHint")}>
          <Link href="/app/email/sending-domain" className={buttonStyles({ variant: "secondary" })}>
            {t("sendingDomain.open")}
          </Link>
        </Card>
      </div>

      <div id="sender" className="mt-8 scroll-mt-6">
        <Card title={t("settings.title")} hint={t("settings.hint")}>
          <MailSettingsPanel settings={settings} canManage={manage} save={saveMailSettings} />
        </Card>
      </div>
    </div>
  );
}
