"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { scheduleProblem, type ScheduleProblem } from "@/lib/email/email";
import { fromWallClock, toWallClock } from "@/lib/posts/time";
import { todayIn } from "@/lib/workspace/time-zone";

import { useMailAction } from "./use-mail-action";

/**
 * Picks a day and time on the workspace's clock and schedules the mailing
 * for it (decision 0058), or moves it when `current` is its time now.
 */
export function ScheduleButton({
  mailingId,
  timeZone,
  zoneLabel,
  current,
  disabled,
  schedule,
  variant = "secondary",
  children,
}: {
  mailingId: string;
  timeZone: string;
  /** The zone's name as the page words it, shown beside the fields. */
  zoneLabel: string;
  current: string | null;
  disabled?: boolean;
  schedule: (locale: string, id: string, sendAt: unknown) => Promise<ActionResult>;
  variant?: "primary" | "secondary";
  children: React.ReactNode;
}) {
  const t = useTranslations("App.email.schedule");
  const locale = useLocale();
  const action = useMailAction(schedule, "schedule");
  const [open, setOpen] = useState(false);
  const [date, setDate] = useState("");
  const [time, setTime] = useState("");
  const [problem, setProblem] = useState<ScheduleProblem | null>(null);

  const start = () => {
    const wall = current ? toWallClock(current, timeZone) : null;
    setDate(wall?.date ?? todayIn(timeZone));
    setTime(wall?.time ?? "09:00");
    setProblem(null);
    setOpen(true);
  };
  const submit = async () => {
    const iso = date && time ? fromWallClock({ date, time }, timeZone) : null;
    const p = scheduleProblem(iso, Boolean(date && time), new Date());
    setProblem(p);
    if (p || !iso) return;
    const result = await action.run([locale, mailingId, iso], current ? t("moved") : t("scheduled"));
    if (result.ok) setOpen(false);
  };

  return (
    <>
      <Button variant={variant} disabled={disabled} onClick={start}>
        {children}
      </Button>
      <Dialog open={open} onOpenChange={setOpen} title={current ? t("moveTitle") : t("title")} description={t("body", { zone: zoneLabel })}>
        <form
          noValidate
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          <div className="grid grid-cols-2 gap-3">
            <Field label={t("date")}>{(ids) => <Input type="date" min={todayIn(timeZone)} value={date} onChange={(e) => setDate(e.target.value)} {...ids} />}</Field>
            <Field label={t("time")}>{(ids) => <Input type="time" step={60} value={time} onChange={(e) => setTime(e.target.value)} {...ids} />}</Field>
          </div>
          {problem && (
            <p role="alert" className="text-[13px] text-bad">
              {t(`problems.${problem}`)}
            </p>
          )}
          <p className="text-[12.5px] leading-[1.5] text-muted">{t("checkedThen")}</p>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setOpen(false)}>{t("cancel")}</Button>
            <Button type="submit" variant="primary" pending={action.pending}>
              {current ? t("move") : t("confirm")}
            </Button>
          </div>
        </form>
      </Dialog>
    </>
  );
}
