import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { PetitionForm } from "@/components/petitions/petition-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { loadTags } from "@/lib/people/server";
import { hasPetitions } from "@/lib/petitions/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createPetition } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.petitions");
  return { title: `${t("newTitle")} — Writ` };
}

// A new petition, saved as a draft: an owner or admin opens it for
// signing from its page.
export default async function NewPetitionPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasPetitions(ws)) notFound();
  const t = await getTranslations("App.petitions");
  if (!can(ws.current.role, "petition.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const tags = await loadTags({ ...ws, locale });

  return (
    <div>
      <Link href="/app/petitions" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <Card className="mt-6 max-w-4xl">
        <PetitionForm petition={null} tags={tags} timeZone={ws.current.timeZone} create={createPetition} />
      </Card>
    </div>
  );
}
