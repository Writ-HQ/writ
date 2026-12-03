import type { Metadata } from "next";
import { hasLocale, useTranslations } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { sections, visibleSections } from "@/components/dashboard/sections";
import { routing } from "@/i18n/routing";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string; section: string }> };

// The sections not yet built: the shell and a title, so the sidebar's
// links lead somewhere. Anything not in the sidebar is a 404, and a
// section the user's role cannot use says so.
const built = ["overview", "settings", "contacts", "casework", "inbox", "posts", "email", "forms", "volunteers"] as const;
const keys = sections.map((s) => s.key).filter((k): k is Exclude<typeof k, (typeof built)[number]> => !(built as readonly string[]).includes(k));
type Key = (typeof keys)[number];
const isSection = (s: string): s is Key => (keys as string[]).includes(s);

export function generateStaticParams() {
  return keys.map((section) => ({ section }));
}

export const dynamicParams = false;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { section } = await params;
  if (!isSection(section)) return {};
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t(section)} — Writ` };
}

export default async function SectionPage({ params }: Props) {
  const { locale, section } = await params;
  if (!hasLocale(routing.locales, locale) || !isSection(section)) notFound();
  const { current } = await requireWorkspace(locale);
  if (!visibleSections(current.role).some((s) => s.key === section)) return <NotForRole section={section} />;
  return <Placeholder section={section} />;
}

function NotForRole({ section }: { section: Key }) {
  const t = useTranslations();
  return (
    <div>
      <PageTitle title={t(`Dashboard.nav.${section}`)} />
      <div className="mt-6"><NoAccess title={t("App.noAccess.title")} body={t("App.noAccess.body")} /></div>
    </div>
  );
}

function Placeholder({ section }: { section: Key }) {
  const t = useTranslations("Dashboard");
  return (
    <div>
      <PageTitle title={t(`nav.${section}`)} description={t(`about.${section}`)} />
      <div className="mt-6 flex h-64 items-center justify-center rounded-2xl border border-dashed border-line text-[13.5px] text-faint">
        {t("soon")}
      </div>
    </div>
  );
}
