import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { PageTitle } from "@/components/dashboard/kit";
import { IntegrationsBrowser } from "@/components/integrations/integrations-browser";
import { routing } from "@/i18n/routing";
import { INTEGRATIONS } from "@/lib/integrations/catalog";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.integrations");
  return { title: `${t("title")} | Writ` };
}

// Everything Writ connects to, and what is planned, by category. Reads
// nothing from the API: whether each can be set up here follows the
// person's role, and the pages it links to check again.
export default async function IntegrationsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.integrations");
  const role = ws.current.role;
  const items = INTEGRATIONS.map((i) => ({ ...i, canSetUp: i.needs === undefined || can(role, i.needs) }));

  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />
      <div className="mt-10">
        <IntegrationsBrowser items={items} />
      </div>
    </div>
  );
}
