import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { MembershipsTable } from "@/components/memberships/memberships-table";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { cn } from "@/lib/cn";
import { filtersFrom, listHref, statuses, typeName } from "@/lib/memberships/memberships";
import { hasMemberships, loadMemberships, loadTypes } from "@/lib/memberships/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("memberships")} — Writ` };
}

// Memberships (decision 0062): who is a member of which type, and where
// each stands, filtered by status and type in the URL. Advocacy groups
// and charities only (the nonprofit pack); owners, admins and staff.
export default async function MembershipsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasMemberships(ws)) notFound();
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.memberships");
  const title = (
    <PageTitle
      title={tn("nav.memberships")}
      description={tn("about.memberships")}
      action={
        <div className="flex flex-wrap gap-2">
          {can(role, "membership.manage") && (
            <Link href="/app/memberships/types" className={buttonStyles({})}>
              {t("types.title")}
            </Link>
          )}
          {can(role, "membership.write") && (
            <Link href="/app/memberships/new" className={buttonStyles({ variant: "primary" })}>
              {t("add")}
            </Link>
          )}
        </div>
      }
    />
  );
  if (!can(role, "membership.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }

  const query = await searchParams;
  const filters = filtersFrom(query);
  const cursor = typeof query.after === "string" ? query.after : undefined;
  const [types, page] = await Promise.all([loadTypes(ctx), loadMemberships(ctx, { ...filters, cursor })]);
  const kept = new URLSearchParams();
  if (filters.status) kept.set("status", filters.status);
  if (filters.type) kept.set("type", filters.type);
  if (cursor) kept.set("after", cursor);

  return (
    <div>
      {title}
      <div className="mt-6 flex flex-col gap-2">
        <nav aria-label={t("statusLabel")} className="flex flex-wrap gap-1.5">
          <Chip on={filters.status === null} href={listHref(filters, { status: null })}>
            {t("allStatuses")}
          </Chip>
          {statuses.map((s) => (
            <Chip key={s} on={filters.status === s} href={listHref(filters, { status: s })}>
              {t(`status.${s}`)}
            </Chip>
          ))}
        </nav>
        {types && types.length > 1 && (
          <nav aria-label={t("typeLabel")} className="flex flex-wrap gap-1.5">
            <Chip on={filters.type === null} href={listHref(filters, { type: null })}>
              {t("allTypes")}
            </Chip>
            {types.map((y) => (
              <Chip key={y.id} on={filters.type === y.id} href={listHref(filters, { type: y.id })}>
                {typeName(y, locale)}
              </Chip>
            ))}
          </nav>
        )}
      </div>
      <Card className="mt-4">
        {page === null || types === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : types.length === 0 ? (
          <p className="text-[13.5px] text-muted">{can(role, "membership.manage") ? t("noTypesManager") : t("noTypes")}</p>
        ) : (
          <MembershipsTable memberships={page.data} types={types} />
        )}
      </Card>
      {page && <Pager className="mt-4" path={`/${locale}/app/memberships`} params={kept} nextCursor={page.next} />}
    </div>
  );
}

function Chip({ on, href, children }: { on: boolean; href: string; children: React.ReactNode }) {
  return (
    <Link
      href={href}
      aria-current={on ? "page" : undefined}
      className={cn("flex h-7 items-center rounded-full px-3 text-[12.5px] font-medium ring-1 ring-line", on ? "bg-ink text-white ring-ink" : "text-ink/75 hover:bg-panel")}
    >
      {children}
    </Link>
  );
}
