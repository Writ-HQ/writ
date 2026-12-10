import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { TypeSettings } from "@/components/memberships/type-settings";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { hasMemberships, loadTypes } from "@/lib/memberships/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createType, updateType } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.memberships.types");
  return { title: `${t("title")} — Writ` };
}

// The workspace's membership types (decision 0062). Owners and admins.
export default async function MembershipTypesPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasMemberships(ws)) notFound();
  const t = await getTranslations("App.memberships");
  if (!can(ws.current.role, "membership.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const types = await loadTypes({ ...ws, locale });

  return (
    <div>
      <Link href="/app/memberships" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("types.title")} description={t("types.description")} />
      </div>
      <Card className="mt-6 max-w-3xl">
        {types === null ? <LoadError title={t("loadError")} body={t("loadErrorBody")} /> : <TypeSettings types={types} actions={{ create: createType, update: updateType }} />}
      </Card>
    </div>
  );
}
