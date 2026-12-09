import { getTranslations } from "next-intl/server";

import { ChecklistSwitch } from "@/components/overview/checklist-switch";
import type { ActionResult } from "@/lib/actions/result";

/**
 * Whether the overview shows the getting-started checklist (decision
 * 0053): owners and admins hide it there, and show it again here.
 */
export async function ChecklistSetting({
  headingId,
  hidden,
  save,
}: {
  headingId: string;
  hidden: boolean;
  save: (locale: string, hidden: boolean) => Promise<ActionResult>;
}) {
  const t = await getTranslations("App.checklist");
  return (
    <div className="flex flex-wrap items-center justify-between gap-4 rounded-[20px] bg-white p-5 ring-1 ring-line">
      <div className="max-w-2xl min-w-0">
        <h2 id={headingId} className="text-[15px] font-semibold tracking-[-0.01em]">
          {t("settingsTitle")}
        </h2>
        <p className="mt-0.5 text-[13.5px] text-muted">{hidden ? t("settingsHidden") : t("settingsShown")}</p>
      </div>
      <ChecklistSwitch hidden={hidden} save={save} />
    </div>
  );
}
