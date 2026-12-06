import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { EmailList, MailboxAddress } from "@/components/cases/case-email";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { subjectTag } from "@/lib/cases/email";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { rotateMailbox } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.caseEmail");
  return { title: `${t("title")} — Writ` };
}

// Email forwarded to cases (decision 0037): the forwarding address, how to
// use it, and the email waiting to be filed.
export default async function CaseEmailPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.caseEmail");
  const back = (
    <Link href="/app/casework" className="text-[13px] text-muted hover:text-ink">
      ← {t("back")}
    </Link>
  );
  if (!can(ws.current.role, "case.write")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {back}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }
  const tenant = { tenant_id: ws.current.id };
  const [mailbox, waiting] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/case-mailbox", { params: { path: tenant } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/case-emails", { params: { path: tenant, query: { filed: false, limit: 100 } } })),
  ]);
  const off = !mailbox.ok && mailbox.code === "provider_not_configured";
  const address = off ? null : orProblem(mailbox, ctx);

  return (
    <div>
      {back}
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("about")} />
      </div>
      <div className="mt-8 grid items-start gap-5 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]">
        <Card title={t("waiting")}>
          <EmailList emails={waiting.ok ? waiting.data.data : null} showCase />
        </Card>
        <Card title={t("address")}>
          {address ? (
            <div className="flex flex-col gap-4">
              <MailboxAddress address={address.address} canRotate={can(ws.current.role, "mail_settings.manage")} rotate={rotateMailbox} />
              <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-[13.5px] leading-[1.55]">
                <li>{t("how.forward")}</li>
                <li>{t("how.subject", { tag: subjectTag(12, locale) })}</li>
                <li>{t("how.attachments")}</li>
                <li>{t("how.others")}</li>
              </ol>
            </div>
          ) : (
            <p className="text-[13.5px] text-muted">{off ? t("off") : t("addressError")}</p>
          )}
        </Card>
      </div>
    </div>
  );
}
