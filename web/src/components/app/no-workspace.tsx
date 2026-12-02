import { useTranslations } from "next-intl";

import { PageTitle } from "@/components/dashboard/kit";

import { EmptyState } from "./states";

/**
 * The app's home for someone who belongs to no workspace yet. Workspaces
 * are joined by invitation (decision 0010), so it says how.
 */
export function NoWorkspace({ email }: { email: string | null }) {
  const t = useTranslations("App.noWorkspace");
  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />
      <EmptyState className="mt-6" title={t("emptyTitle")} body={email ? t("bodyWithEmail", { email }) : t("body")} />
    </div>
  );
}
