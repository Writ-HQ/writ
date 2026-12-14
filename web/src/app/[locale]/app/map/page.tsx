import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { MapView } from "@/components/map/map-view";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { redirectForProblem } from "@/lib/auth/server";
import { loadTopics } from "@/lib/cases/server";
import { loadMapLists } from "@/lib/map/server";
import { loadTags } from "@/lib/people/server";
import { loadDistrictSets, loadRiding } from "@/lib/places/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("map")} | Writ` };
}

// The map (decision 0075): where the workspace's people, or the people
// with open cases, are, counted in squares until close up, with its riding
// drawn on top. Owners, admins and staff.
export default async function MapPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const title = <PageTitle title={tn("nav.map")} description={tn("about.map")} />;
  if (!can(role, "map.read")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const cases = can(role, "case.read");
  const me = await getMe(ws.session);
  if (!me.ok) redirectForProblem(me.problem, ws.session, locale);
  const [riding, sets, lists, tags, topics] = await Promise.all([
    loadRiding(ctx),
    loadDistrictSets(ctx),
    loadMapLists(ctx),
    loadTags(ctx),
    cases ? loadTopics(ctx) : Promise.resolve([]),
  ]);
  // Clicking the map names the riding there in the workspace's own set,
  // or the newest federal set.
  const lookupSet = riding?.set.id ?? sets.find((s) => s.level === "federal")?.id ?? null;

  return (
    <div>
      {title}
      <div className="mt-6">
        <MapView
          apiBase={process.env.NEXT_PUBLIC_API_URL ?? ""}
          riding={riding ?? null}
          lookupSet={lookupSet}
          lists={lists}
          tags={tags.map(({ id, name }) => ({ id, name }))}
          topics={topics.map(({ id, name }) => ({ id, name }))}
          cases={cases}
          me={me.data.id}
        />
      </div>
    </div>
  );
}
