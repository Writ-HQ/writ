import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { PaymentsTable } from "@/components/payments/payments-table";
import { RequestPayment } from "@/components/payments/request-payment";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { loadPaymentAccount, loadPayments, takesPayments } from "@/lib/payments/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { requestPayment, stopMonthly } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<{ after?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("payments")} | Writ` };
}

// Payments (decisions 0057, 0088 and 0089): links to Writ's pay page,
// paid once or every month through the workspace's own Helcim account,
// and what was paid; monthly payments can be stopped here. Advocacy
// groups, charities and businesses only (the payments pack); owners,
// admins and staff.
export default async function PaymentsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!takesPayments(ws)) notFound();
  const ctx = { ...ws, locale };
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.payments");
  if (!can(ws.current.role, "payment.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const { after } = await searchParams;
  const cursor = typeof after === "string" ? after : undefined;
  const [account, payments] = await Promise.all([loadPaymentAccount(ctx), loadPayments(ctx, { cursor })]);
  const ready = account?.status === "active";
  const kept = new URLSearchParams(cursor ? { after: cursor } : {});

  return (
    <div>
      <PageTitle
        title={tn("nav.payments")}
        description={tn("about.payments")}
        action={
          <Link href="/app/settings/payments" className={buttonStyles({})}>
            {t("helcimAccount")}
          </Link>
        }
      />
      <div className="mt-6 flex flex-col gap-6">
        {account && !ready && (
          <Card>
            <div className="flex flex-col gap-3 text-[15.5px]">
              <p>{t(`notReady.${account.status}`)}</p>
              <div>
                <Link href="/app/settings/payments" className="text-[15px] font-medium underline underline-offset-2">
                  {can(ws.current.role, "payment.manage") ? t("notReady.toSettings") : t("notReady.see")}
                </Link>
              </div>
            </div>
          </Card>
        )}
        {ready && can(ws.current.role, "payment.request") && (
          <Card title={t("request.title")} hint={t("request.hint")}>
            <RequestPayment request={requestPayment} />
          </Card>
        )}
        <section aria-labelledby="payments-heading" className="flex flex-col gap-3">
          <h2 id="payments-heading" className="text-[16.5px] font-semibold">
            {t("listTitle")}
          </h2>
          {payments === null ? <LoadError title={t("loadError")} body={t("loadErrorBody")} /> : <PaymentsTable payments={payments.data} stop={can(ws.current.role, "payment.request") ? stopMonthly : undefined} />}
          {payments && <Pager path={`/${locale}/app/payments`} params={kept} nextCursor={payments.next} />}
          <p className="text-[14px] leading-[1.5] text-muted">{t("inHelcim")}</p>
        </section>
      </div>
    </div>
  );
}
