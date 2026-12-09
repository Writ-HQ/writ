import { useTranslations } from "next-intl";

import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";

import { buttonStyles } from "./button";
import { EmptyState } from "./states";

/**
 * The app's home for someone who belongs to no workspace yet. Workspaces
 * are joined by invitation (decision 0010), so it says how; a platform
 * admin, who may create one, also gets a button to the form, which has a
 * page of its own (/app/new-workspace).
 */
export function NoWorkspace({ email, canCreate = false }: { email: string | null; canCreate?: boolean }) {
  const t = useTranslations("App.noWorkspace");
  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />
      {canCreate && (
        <div className="mt-6 flex flex-wrap items-center justify-between gap-4 rounded-[20px] bg-white p-5 ring-1 ring-line">
          <div className="min-w-0 max-w-xl">
            <h2 className="text-[15px] font-semibold tracking-[-0.01em]">{t("createTitle")}</h2>
            <p className="mt-0.5 text-[13.5px] text-muted">{t("createBody")}</p>
          </div>
          <Link href="/app/new-workspace" className={buttonStyles({ variant: "primary" })}>
            {t("create")}
          </Link>
        </div>
      )}
      <EmptyState className="mt-6" title={t("emptyTitle")} body={email ? t("bodyWithEmail", { email }) : t("body")} />
    </div>
  );
}
