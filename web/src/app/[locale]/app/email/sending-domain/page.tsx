import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { SendingDomainPanel } from "@/components/email/sending-domain";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { addSendingDomain, changeSendingAddress, removeSendingDomain } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.email.sendingDomain");
  return { title: `${t("title")} | Writ` };
}

// The workspace's own sending domain (decision 0091): staff see where its
// email comes from; owners and admins add, change and remove it.
export default async function SendingDomainPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.email.sendingDomain");
  const role = ws.current.role;
  if (!can(role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        <PageTitle title={t("title")} description={t("intro")} />
        <NoAccess title={tx("title")} body={tx("body")} />
      </div>
    );
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/sending-domain", { params: { path: { tenant_id: ws.current.id } } }));
  const state = orProblem(got, ctx);

  return (
    <div>
      <PageTitle title={t("title")} description={t("intro")} />
      <p className="mt-2 text-[15px]">
        <Link href="/app/email" className="font-medium underline underline-offset-2">
          {t("back")}
        </Link>
      </p>
      <div className="mt-6 flex flex-col gap-6">
        {!state ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : !state.available && !state.domain ? (
          <Card>
            <p className="text-[15px] text-muted">{t("errors.noMail")}</p>
          </Card>
        ) : (
          <Card>
            <SendingDomainPanel
              domain={state.domain}
              canManage={can(role, "mail_settings.manage")}
              timeZone={ws.current.timeZone}
              add={addSendingDomain}
              change={changeSendingAddress}
              remove={removeSendingDomain}
            />
          </Card>
        )}
        <Card title={t("about.title")}>
          <ul className="flex list-disc flex-col gap-2 pl-5 text-[15px] leading-[1.55]">
            <li>{t("about.what")}</li>
            <li>{t("about.notWhat")}</li>
            <li>{t("about.replies")}</li>
            <li>{t("about.dmarc")}</li>
          </ul>
        </Card>
      </div>
    </div>
  );
}
