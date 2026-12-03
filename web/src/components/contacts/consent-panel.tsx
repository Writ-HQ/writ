"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useFormatter, useLocale, useTimeZone, useTranslations } from "next-intl";
import { useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input, Select } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { consentChannels, recordableSources, type ConsentChange, type ConsentChannel, type ConsentStatus } from "@/lib/people/people";
import { DEFAULT_TIME_ZONE, todayIn } from "@/lib/workspace/time-zone";

const tone: Record<ConsentStatus, string> = {
  opted_in: "bg-positive-soft text-good",
  opted_out: "bg-bad/[0.07] text-bad",
  not_asked: "bg-ink/[0.05] text-ink/60",
};

/**
 * Consent by channel now, its history, and recording a change (decision
 * 0013). A change is added, never edited: the history is the record.
 */
export function ConsentPanel({
  personId,
  consent,
  history,
  canWrite,
  record,
}: {
  personId: string;
  consent: Record<ConsentChannel, ConsentStatus>;
  /** Newest first; null when it could not be loaded. */
  history: ConsentChange[] | null;
  canWrite: boolean;
  record: (locale: string, personId: string, input: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.consent");
  const format = useFormatter();
  const [open, setOpen] = useState(false);
  return (
    <div className="flex flex-col gap-4 text-[13.5px]">
      <ul className="grid grid-cols-2 gap-2">
        {consentChannels.map((c) => (
          <li key={c} className="flex items-center justify-between gap-2 rounded-xl bg-panel px-3 py-2">
            <span>{t(`channels.${c}`)}</span>
            <span className={cn("rounded-full px-2 py-0.5 text-[12px] font-medium", tone[consent[c]])}>{t(`statuses.${consent[c]}`)}</span>
          </li>
        ))}
      </ul>
      {canWrite && (
        <div>
          <Button size="sm" onClick={() => setOpen(true)}>
            {t("record")}
          </Button>
        </div>
      )}
      <div>
        <p className="text-[12px] font-medium text-muted">{t("history")}</p>
        {history === null ? (
          <p className="mt-1 text-muted">{t("historyError")}</p>
        ) : history.length === 0 ? (
          <p className="mt-1 text-muted">{t("noHistory")}</p>
        ) : (
          <ol className="mt-1.5 flex flex-col gap-2">
            {history.map((h) => (
              <li key={h.id} className="leading-[1.45]">
                <span className="font-medium">
                  {t(`channels.${h.channel}`)}: {t(`statuses.${h.status}`)}
                </span>
                <span className="text-muted">
                  {" · "}
                  {t(`sources.${h.source}`)}
                  {" · "}
                  {format.dateTime(new Date(h.occurred_at), { dateStyle: "medium" })}
                  {h.recorded_by ? ` · ${t("by", { name: h.recorded_by.display_name || t("formerMember") })}` : ""}
                </span>
                {h.note && <span className="block text-[12.5px] text-ink/70">{h.note}</span>}
              </li>
            ))}
          </ol>
        )}
      </div>
      <Dialog open={open} onOpenChange={setOpen} title={t("recordTitle")} description={t("recordBody")}>
        {open && <RecordForm personId={personId} record={record} onDone={() => setOpen(false)} />}
      </Dialog>
    </div>
  );
}

/** `today` is the date on the workspace's clock, which consent may not be after. */
const schemaFor = (today: string) =>
  z.object({
  channel: z.enum(consentChannels as [ConsentChannel, ...ConsentChannel[]]),
  status: z.enum(["opted_in", "opted_out"]),
  source: z.enum(recordableSources as [string, ...string[]]),
  on: z.iso.date().refine((d) => d <= today, "future"),
  note: z.string().max(500),
});
type Values = z.infer<ReturnType<typeof schemaFor>>;

function RecordForm({ personId, record, onDone }: { personId: string; record: (locale: string, personId: string, input: unknown) => Promise<ActionResult>; onDone: () => void }) {
  const t = useTranslations("App.consent");
  const locale = useLocale();
  const { run, pending } = useAction(record);
  const today = todayIn(useTimeZone() ?? DEFAULT_TIME_ZONE);
  const schema = useMemo(() => schemaFor(today), [today]);
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { channel: "email", status: "opted_in", source: "in_person", on: today, note: "" },
  });
  const submit = form.handleSubmit(async (values) => {
    const result = await run([locale, personId, values], t("recorded"));
    if (result.ok) onDone();
  });
  const errors = form.formState.errors;
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("channel")}>
          {(ids) => (
            <Select {...ids} {...form.register("channel")}>
              {consentChannels.map((c) => (
                <option key={c} value={c}>
                  {t(`channels.${c}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label={t("status")}>
          {(ids) => (
            <Select {...ids} {...form.register("status")}>
              <option value="opted_in">{t("statuses.opted_in")}</option>
              <option value="opted_out">{t("statuses.opted_out")}</option>
            </Select>
          )}
        </Field>
        <Field label={t("source")}>
          {(ids) => (
            <Select {...ids} {...form.register("source")}>
              {recordableSources.map((s) => (
                <option key={s} value={s}>
                  {t(`sources.${s}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label={t("on")} error={errors.on ? t("onInvalid") : undefined}>
          {(ids) => <Input type="date" max={today} {...ids} {...form.register("on")} />}
        </Field>
      </div>
      <Field label={t("note")} hint={t("noteHint")} error={errors.note ? t("noteTooLong") : undefined}>
        {(ids) => <Input maxLength={500} autoComplete="off" {...ids} {...form.register("note")} />}
      </Field>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("save")}
        </Button>
      </div>
    </form>
  );
}
