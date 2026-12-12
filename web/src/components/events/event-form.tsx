"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { CAPACITY_MAX, checkEvent, DESCRIPTION_MAX, eventForm, PLACE_MAX, TITLE_MAX, URL_MAX, type Event, type EventForm as Form, type EventProblem } from "@/lib/events/events";
import { isTimeZone, zoneName } from "@/lib/workspace/time-zone";

const none = async (): Promise<ActionResult<never>> => badInput;

type Props = {
  /** The event to change; null for a new one. */
  event: Event | null;
  timeZone: string;
  today: string;
  create?: (locale: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  onDone?: () => void;
};

/**
 * An event's details: its title and description in English, French or
 * both, where (a place, an online link, or both), when on the workspace's
 * clock, how many places, and whether its page takes answers.
 */
export function EventForm({ event, timeZone, today, create, update, onDone }: Props) {
  const t = useTranslations("App.events.form");
  const tc = useTranslations("App.clock");
  const locale = useLocale();
  const router = useRouter();
  const make = useAction<[string, unknown], { id: string }>(create ?? none);
  const change = useAction<[string, string, unknown], null>(update ?? none);
  const [f, setF] = useState<Form>(() => eventForm(event, timeZone, today));
  const [problems, setProblems] = useState<Partial<Record<EventProblem, true>>>({});
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((was) => ({ ...was, [k]: v }));
  const error = (p: EventProblem) => (problems[p] ? t(`problems.${p}`) : undefined);
  const codes = {
    conflict: t("cannotChange"),
    mail_settings_required: t("needsMailSettings"),
  };

  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const checked = checkEvent(f, timeZone);
        if (!checked.ok) return setProblems(checked.problems);
        setProblems({});
        if (event) {
          const got = await change.run([locale, event.id, checked.body], t("saved"), codes);
          if (got.ok) onDone?.();
        } else {
          const got = await make.run([locale, checked.body], t("added"), codes);
          if (got.ok) router.push(`/app/events/${got.data.id}`);
        }
      }}
    >
      <Field label={t("titleEn")} error={error("title")}>
        {(p) => <Input {...p} lang="en" maxLength={TITLE_MAX} value={f.titleEn} onChange={(e) => set("titleEn", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("titleFr")}>
        {(p) => <Input {...p} lang="fr" maxLength={TITLE_MAX} value={f.titleFr} onChange={(e) => set("titleFr", e.target.value)} autoComplete="off" />}
      </Field>
      <div className="grid grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)] gap-3">
        <Field label={t("startDate")} error={error("time")}>
          {(p) => <Input {...p} type="date" value={f.startDate} onChange={(e) => set("startDate", e.target.value)} />}
        </Field>
        <Field label={t("startTime")}>{(p) => <Input {...p} type="time" value={f.startTime} onChange={(e) => set("startTime", e.target.value)} />}</Field>
      </div>
      <div className="grid grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)] gap-3">
        <Field label={t("endDate")} error={error("length")}>
          {(p) => <Input {...p} type="date" value={f.endDate} onChange={(e) => set("endDate", e.target.value)} />}
        </Field>
        <Field label={t("endTime")}>{(p) => <Input {...p} type="time" value={f.endTime} onChange={(e) => set("endTime", e.target.value)} />}</Field>
      </div>
      <Field label={t("place")} hint={t("placeHint")} error={error("place")}>
        {(p) => <Input {...p} maxLength={PLACE_MAX} value={f.place} onChange={(e) => set("place", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("onlineUrl")} hint={t("onlineUrlHint")} error={error("onlineUrl")}>
        {(p) => (
          <Input
            {...p}
            type="url"
            inputMode="url"
            maxLength={URL_MAX}
            placeholder="https://"
            value={f.onlineUrl}
            onChange={(e) => set("onlineUrl", e.target.value)}
            autoComplete="off"
          />
        )}
      </Field>
      <Field label={t("capacity")} hint={t("capacityHint")} error={error("capacity")}>
        {(p) => <Input {...p} type="number" min={1} max={CAPACITY_MAX} inputMode="numeric" value={f.capacity} onChange={(e) => set("capacity", e.target.value)} />}
      </Field>
      <div className="hidden sm:block" />
      <Field label={t("descriptionEn")} error={error("description")}>
        {(p) => <Textarea {...p} lang="en" maxLength={DESCRIPTION_MAX} value={f.descriptionEn} onChange={(e) => set("descriptionEn", e.target.value)} />}
      </Field>
      <Field label={t("descriptionFr")}>
        {(p) => <Textarea {...p} lang="fr" maxLength={DESCRIPTION_MAX} value={f.descriptionFr} onChange={(e) => set("descriptionFr", e.target.value)} />}
      </Field>
      <label className="flex items-start gap-2 text-[13.5px] sm:col-span-2">
        <input type="checkbox" className="mt-0.5 size-4 accent-ink" checked={f.public} onChange={(e) => set("public", e.target.checked)} />
        <span>
          <span className="font-medium">{t("public")}</span>
          <span className="block text-[12.5px] text-muted">{t("publicHint")}</span>
        </span>
      </label>
      <p className="text-[12.5px] text-muted sm:col-span-2">
        {t("timeZone", {
          zone: isTimeZone(timeZone) ? tc(`zones.${zoneName(timeZone)}`) : timeZone,
        })}
      </p>
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={make.pending || change.pending}>
          {event ? t("save") : t("add")}
        </Button>
      </div>
    </form>
  );
}
