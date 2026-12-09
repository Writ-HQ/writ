import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { PaymentAccountCard } from "@/components/payments/payment-account";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { loadPaymentAccount, takesPayments } from "@/lib/payments/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { disconnectAccount, refreshAccount, startOnboarding } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<{ stripe?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.payments.account");
  return { title: `${t("title")} — Writ` };
}

// Settings → Payments: the workspace's Stripe account (decision 0057).
// Stripe's set-up pages send the owner back here with ?stripe=return, or
// ?stripe=refresh when the link has expired.
export default async function PaymentSettingsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!takesPayments(ws)) notFound();
  const t = await getTranslations("App.payments");
  if (!can(ws.current.role, "payment.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const { stripe } = await searchParams;
  const back = stripe === "return" || stripe === "refresh" ? stripe : null;
  const account = await loadPaymentAccount({ ...ws, locale });

  return (
    <div>
      <PageTitle title={t("account.title")} description={t("account.description")} />
      <div className="mt-6 flex max-w-2xl flex-col gap-4">
        {account === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : (
          <PaymentAccountCard
            account={account}
            canManage={can(ws.current.role, "payment.manage")}
            back={back}
            actions={{ start: startOnboarding, refresh: refreshAccount, disconnect: disconnectAccount }}
          />
        )}
        <Link href="/app/payments" className="text-[13.5px] font-medium underline underline-offset-2">
          {t("toPayments")}
        </Link>
      </div>
    </div>
  );
}
