import { useTranslations } from "next-intl";

import { PageTitle } from "@/components/dashboard/kit";
import type { ActionResult } from "@/lib/actions/result";
import type { NewWorkspaceValues } from "@/lib/workspace/create";

import { CreateWorkspace } from "./create-workspace";
import { EmptyState } from "./states";

/**
 * The app's home for someone who belongs to no workspace yet. Workspaces
 * are joined by invitation (decision 0010), so it says how; a platform
 * admin, who may create one, is given the form (`create`).
 */
export function NoWorkspace({
  email,
  create,
}: {
  email: string | null;
  create?: (locale: string, values: NewWorkspaceValues) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.noWorkspace");
  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />
      <EmptyState className="mt-6" title={t("emptyTitle")} body={email ? t("bodyWithEmail", { email }) : t("body")} />
      {create && (
        <section aria-labelledby="new-workspace-heading" className="mt-8">
          <CreateWorkspace headingId="new-workspace-heading" create={create} />
        </section>
      )}
    </div>
  );
}
