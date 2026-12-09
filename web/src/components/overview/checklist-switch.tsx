"use client";

import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/**
 * Hides the getting-started checklist for everyone, or shows it again.
 * `hidden` is what it is now; pressing the button changes it.
 */
export function ChecklistSwitch({ hidden, save, variant }: { hidden: boolean; save: (locale: string, hidden: boolean) => Promise<ActionResult>; variant?: "quiet" }) {
  const t = useTranslations("App.checklist");
  const locale = useLocale();
  const { run, pending } = useAction(save);
  return (
    <Button type="button" variant={variant === "quiet" ? "ghost" : "secondary"} size={variant === "quiet" ? "sm" : "md"} pending={pending} onClick={() => void run([locale, !hidden], hidden ? t("shown") : t("hiddenToast"))}>
      {hidden ? t("show") : t("hide")}
    </Button>
  );
}
