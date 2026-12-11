import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { FilterChip } from "@/components/app/filter-chip";
import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { PetitionsTable } from "@/components/petitions/petitions-table";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { statuses, statusFrom } from "@/lib/petitions/petitions";
import { hasPetitions, loadPetitions } from "@/lib/petitions/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("petitions")} — Writ` };
}

// Petitions (decision 0068): every petition, newest first, or those of one
// status. Campaigns, advocacy groups and charities (the petitions pack);
// owners, admins and staff.
export default async function PetitionsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasPetitions(ws)) notFound();
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.petitions");
  if (!can(role, "petition.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }

  const query = await searchParams;
  const status = statusFrom(query);
  const cursor = typeof query.after === "string" ? query.after : undefined;
  const page = await loadPetitions({ ...ws, locale }, status, cursor);
  const kept = new URLSearchParams(status ? { status } : {});
  if (cursor) kept.set("after", cursor);

  return (
    <div>
      <PageTitle
        title={tn("nav.petitions")}
        description={tn("about.petitions")}
        action={
          can(role, "petition.write") && (
            <Link href="/app/petitions/new" className={buttonStyles({ variant: "primary" })}>
              {t("add")}
            </Link>
          )
        }
      />
      <nav aria-label={t("statusLabel")} className="mt-6 flex flex-wrap gap-1.5">
        <FilterChip on={status === null} href="/app/petitions">
          {t("all")}
        </FilterChip>
        {statuses.map((s) => (
          <FilterChip key={s} on={status === s} href={`/app/petitions?status=${s}`}>
            {t(`status.${s}`)}
          </FilterChip>
        ))}
      </nav>
      <Card className="mt-4">
        {page === null ? (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        ) : page.data.length === 0 ? (
          <p className="text-[13.5px] text-muted">{t(status ? "noneOfStatus" : "none")}</p>
        ) : (
          <PetitionsTable petitions={page.data} timeZone={ws.current.timeZone} />
        )}
      </Card>
      {page && <Pager className="mt-4" path={`/${locale}/app/petitions`} params={kept} nextCursor={page.next} />}
    </div>
  );
}
