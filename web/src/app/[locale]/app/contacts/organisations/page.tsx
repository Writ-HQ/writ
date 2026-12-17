import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { OrganisationsView } from "@/components/organisations/organisations-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { LIST_PAGE } from "@/lib/paging";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { searchOrganisations } from "./actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.organisations");
  return { title: `${t("title")} | Writ` };
}

// The workspace's organisations by name (decision 0049): employers,
// schools, clubs, businesses and groups people belong to.
export default async function OrganisationsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  const after = (await searchParams).after;
  const cursor = typeof after === "string" && after ? after : undefined;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.organisations");
  if (!can(role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const add = can(role, "person.write") ? (
    <Link href="/app/contacts/organisations/new" className={buttonStyles({ variant: "primary" })}>
      {t("add")}
    </Link>
  ) : undefined;
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/organisations", { params: { path: { tenant_id: ws.current.id }, query: { limit: LIST_PAGE, ...(cursor ? { cursor } : {}) } } }),
  );
  const page = orProblem(got, ctx);

  return (
    <div>
      <Link href="/app/contacts" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} action={add} />
      </div>
      <div className="mt-6">
        {page ? (
          <OrganisationsView initial={page.data} nextCursor={page.page.next_cursor ?? null} search={searchOrganisations} />
        ) : (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        )}
      </div>
    </div>
  );
}
