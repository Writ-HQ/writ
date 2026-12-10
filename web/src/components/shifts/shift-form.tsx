"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { checkShift, DESCRIPTION_MAX, PLACE_MAX, shiftForm, skillName, SPOTS_MAX, TITLE_MAX, type Shift, type ShiftForm as Form, type ShiftProblem, type Skill } from "@/lib/shifts/shifts";
import { isTimeZone, zoneName } from "@/lib/workspace/time-zone";

const none = async (): Promise<ActionResult<never>> => badInput;

type Props = {
  /** The shift to change; null for a new one. */
  shift: Shift | null;
  skills: Skill[];
  timeZone: string;
  today: string;
  create?: (locale: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  onDone?: () => void;
};

/**
 * A shift's details: its title and description in English, French or
 * both, where, the day and times on the workspace's clock, how many people
 * it needs, the skills it wants, and whether its page takes signups.
 */
export function ShiftForm({ shift, skills, timeZone, today, create, update, onDone }: Props) {
  const t = useTranslations("App.shifts.form");
  const locale = useLocale();
  const router = useRouter();
  const tc = useTranslations("App.clock");
  const make = useAction<[string, unknown], { id: string }>(create ?? none);
  const change = useAction<[string, string, unknown], null>(update ?? none);
  const [f, setF] = useState<Form>(() => shiftForm(shift, timeZone, today));
  const [problems, setProblems] = useState<Partial<Record<ShiftProblem, true>>>({});
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((was) => ({ ...was, [k]: v }));
  // Archived skills stay on a shift that has them, and are not offered otherwise.
  const offered = skills.filter((s) => !s.archived || f.skillIds.includes(s.id));
  const error = (p: ShiftProblem) => (problems[p] ? t(`problems.${p}`) : undefined);

  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const checked = checkShift(f, timeZone);
        if (!checked.ok) return setProblems(checked.problems);
        setProblems({});
        if (shift) {
          const got = await change.run([locale, shift.id, checked.body], t("saved"), { conflict: t("cannotChange") });
          if (got.ok) {
            router.refresh();
            onDone?.();
          }
        } else {
          const got = await make.run([locale, checked.body], t("added"));
          if (got.ok) router.push(`/app/shifts/${got.data.id}`);
        }
      }}
    >
      <Field label={t("titleEn")} error={error("title")}>
        {(p) => <Input {...p} lang="en" maxLength={TITLE_MAX} value={f.titleEn} onChange={(e) => set("titleEn", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("titleFr")}>{(p) => <Input {...p} lang="fr" maxLength={TITLE_MAX} value={f.titleFr} onChange={(e) => set("titleFr", e.target.value)} autoComplete="off" />}</Field>
      <Field label={t("date")} error={error("time")}>
        {(p) => <Input {...p} type="date" value={f.date} onChange={(e) => set("date", e.target.value)} />}
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label={t("start")}>{(p) => <Input {...p} type="time" value={f.start} onChange={(e) => set("start", e.target.value)} />}</Field>
        <Field label={t("end")} hint={f.end <= f.start ? t("nextDay") : undefined} error={error("length")}>
          {(p) => <Input {...p} type="time" value={f.end} onChange={(e) => set("end", e.target.value)} />}
        </Field>
      </div>
      <Field label={t("place")} hint={t("placeHint")} error={error("place")}>
        {(p) => <Input {...p} maxLength={PLACE_MAX} value={f.place} onChange={(e) => set("place", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("spots")} hint={t("spotsHint")} error={error("spots")}>
        {(p) => <Input {...p} type="number" min={1} max={SPOTS_MAX} inputMode="numeric" value={f.spots} onChange={(e) => set("spots", e.target.value)} />}
      </Field>
      <Field label={t("descriptionEn")} error={error("description")}>
        {(p) => <Textarea {...p} lang="en" maxLength={DESCRIPTION_MAX} value={f.descriptionEn} onChange={(e) => set("descriptionEn", e.target.value)} />}
      </Field>
      <Field label={t("descriptionFr")}>
        {(p) => <Textarea {...p} lang="fr" maxLength={DESCRIPTION_MAX} value={f.descriptionFr} onChange={(e) => set("descriptionFr", e.target.value)} />}
      </Field>
      {offered.length > 0 && (
        <fieldset className="sm:col-span-2">
          <legend className="text-[13px] font-medium text-ink/80">{t("skills")}</legend>
          <p className="mt-1 text-[12.5px] text-muted">{t("skillsHint")}</p>
          <div className="mt-2 flex flex-wrap gap-x-4 gap-y-2 text-[13.5px]">
            {offered.map((s) => (
              <label key={s.id} className="flex items-center gap-2">
                <input
                  type="checkbox"
                  className="size-4 accent-ink"
                  checked={f.skillIds.includes(s.id)}
                  onChange={(e) => set("skillIds", e.target.checked ? [...f.skillIds, s.id] : f.skillIds.filter((x) => x !== s.id))}
                />
                {skillName(s, locale)}
              </label>
            ))}
          </div>
          {problems.skills && <p className="mt-1.5 text-[12.5px] text-bad">{t("problems.skills")}</p>}
        </fieldset>
      )}
      <label className="flex items-start gap-2 text-[13.5px] sm:col-span-2">
        <input type="checkbox" className="mt-0.5 size-4 accent-ink" checked={f.public} onChange={(e) => set("public", e.target.checked)} />
        <span>
          <span className="font-medium">{t("public")}</span>
          <span className="block text-[12.5px] text-muted">{t("publicHint")}</span>
        </span>
      </label>
      <p className="text-[12.5px] text-muted sm:col-span-2">{t("timeZone", { zone: isTimeZone(timeZone) ? tc(`zones.${zoneName(timeZone)}`) : timeZone })}</p>
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={make.pending || change.pending}>
          {shift ? t("save") : t("add")}
        </Button>
      </div>
    </form>
  );
}
