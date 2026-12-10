"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { reviewThreshold } from "@/lib/email/email";

import { useMailAction } from "./use-mail-action";

/**
 * A trial workspace's large first mailing while Writ reviews it (decision
 * 0067): what is happening, and for an owner or admin, taking it back to a
 * draft.
 */
export function MailingReviewCard({
  mailingId,
  requestedAt,
  timeZone,
  canWithdraw,
  withdraw,
}: {
  mailingId: string;
  requestedAt: string | null;
  timeZone: string;
  canWithdraw: boolean;
  withdraw: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.email.review");
  const format = useFormatter();
  const locale = useLocale();
  const back = useMailAction(withdraw, "unschedule");
  return (
    <div className="flex flex-col gap-3 text-[13.5px] leading-[1.55]">
      <p className="text-ink/85">{t("body", { threshold: format.number(reviewThreshold) })}</p>
      {requestedAt && (
        <p className="text-muted">{t("requested", { date: format.dateTime(new Date(requestedAt), { dateStyle: "medium", timeStyle: "short", timeZone }) })}</p>
      )}
      {canWithdraw ? (
        <div className="flex flex-col gap-1.5">
          <div>
            <Button pending={back.pending} onClick={() => void back.run([locale, mailingId], t("withdrawn"))}>
              {t("withdraw")}
            </Button>
          </div>
          <p className="text-[12.5px] text-muted">{t("withdrawHint")}</p>
        </div>
      ) : (
        <p className="text-[12.5px] text-muted">{t("askToWithdraw")}</p>
      )}
    </div>
  );
}
