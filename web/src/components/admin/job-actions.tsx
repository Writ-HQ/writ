"use client";

import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

type JobAction = (locale: string, id: number) => Promise<ActionResult>;

/**
 * Run a background job again, or cancel one still waiting (decision 0078):
 * one click each, no confirmation; the API records both in the admin
 * panel's activity. Only the buttons the job's state allows are given.
 */
export function JobActions({ id, kind, retry, cancel }: { id: number; kind: string; retry?: JobAction; cancel?: JobAction }) {
  const t = useTranslations("App.admin.jobs");
  const locale = useLocale();
  const again = useAction(retry ?? noAction);
  const stop = useAction(cancel ?? noAction);
  const busy = again.pending || stop.pending;
  // Someone else changed it first, or the worker took it.
  const moved = { conflict: t("moved"), not_found: t("gone") };
  return (
    <div className="flex justify-end gap-2">
      {retry && (
        <Button size="sm" pending={again.pending} disabled={busy} aria-label={t("retryLabel", { kind, id })} onClick={() => void again.run([locale, id], t("retried"), moved)}>
          {t("retry")}
        </Button>
      )}
      {cancel && (
        <Button size="sm" variant="ghost" pending={stop.pending} disabled={busy} aria-label={t("cancelLabel", { kind, id })} onClick={() => void stop.run([locale, id], t("cancelled"), moved)}>
          {t("cancel")}
        </Button>
      )}
    </div>
  );
}

async function noAction(): Promise<ActionResult> {
  return { ok: false, error: "bad_input" };
}
