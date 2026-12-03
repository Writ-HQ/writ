import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { account } from "@/components/dashboard/data";
import { Overview } from "@/components/dashboard/overview";
import { DashboardShell } from "@/components/dashboard/shell";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("overview")} — Writ`, robots: { index: false } };
}

// The dashboard with fictional data only, for the landing page's hero
// (src/components/landing/dashboard-preview.tsx), which frames it. Public,
// so it must never show a real account or a real tenant's data: it calls
// no API and reads no session. Only this site may frame it
// (next.config.ts).
export default function PreviewPage() {
  return (
    <DashboardShell account={account}>
      <Overview />
    </DashboardShell>
  );
}
