import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { firstName } from "@/components/dashboard/account";
import { account, cases, inbox, listKeys, pageName, tasks, upcoming, workspace } from "@/components/dashboard/data";
import { DashboardShell } from "@/components/dashboard/shell";
import { WorkspaceOverview } from "@/components/overview/workspace-overview";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("overview")} — Writ`, robots: { index: false } };
}

/** Rebuilt hourly, so the fictional posts are always still to come. */
export const revalidate = 3600;

const HOUR_MS = 3_600_000;

/** The start of the current hour: the fictional posts are timed from it. */
const thisHour = () => Math.floor(Date.now() / HOUR_MS) * HOUR_MS;

// The dashboard with fictional data only, for the landing page's hero
// (src/components/landing/dashboard-preview.tsx), which frames it. It is
// the app's own overview (WorkspaceOverview) fed with made-up data in the
// API's shape, so it shows what Writ really does. Public, so it must never
// show a real account or a real tenant's data: it calls no API and reads
// no session. Only this site may frame it (next.config.ts).
export default async function PreviewPage() {
  const t = await getTranslations("Dashboard.preview");
  // Posts go out on the hour, a day or more from now.
  const hour = thisHour();
  const posts = upcoming.map((p) => ({
    id: p.key,
    text: t(`posts.${p.key}`),
    at: new Date(hour + p.inHours * HOUR_MS).toISOString(),
    account: pageName(p.platform),
    platform: p.platform,
  }));

  return (
    <DashboardShell account={account}>
      <WorkspaceOverview
        name={firstName(account)}
        workspace={workspace}
        role={workspace.role}
        today={{ tasks, cases }}
        lists={listKeys.map((k) => ({ id: k, name: t(`lists.${k}`) }))}
        inbox={inbox}
        posts={posts}
      />
    </DashboardShell>
  );
}
