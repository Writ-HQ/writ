import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { BillingCard } from "@/components/billing/billing-card";
import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { loadBilling } from "@/lib/billing/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { openPortal, startCheckout } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<{ stripe?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.billing");
  return { title: `${t("title")} — Writ` };
}

// Settings → Billing: the workspace's subscription to Writ (decision
// 0065). Owners only. Stripe Checkout sends the owner back here with
// ?stripe=done or ?stripe=cancelled, and the portal with ?stripe=portal.
export default async function BillingSettingsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.billing");
  if (!can(ws.current.role, "billing.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const { stripe } = await searchParams;
  const returnedFrom = stripe === "done" || stripe === "cancelled" ? stripe : null;
  const account = await loadBilling({ ...ws, locale });

  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />
      <div className="mt-6 flex max-w-2xl flex-col gap-4">
        {account === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : (
          <BillingCard account={account} timeZone={ws.current.timeZone} returnedFrom={returnedFrom} actions={{ checkout: startCheckout, portal: openPortal }} />
        )}
        <Link href="/app/settings#plan" className="text-[13.5px] font-medium underline underline-offset-2">
          {t("toSettings")}
        </Link>
      </div>
    </div>
  );
}
