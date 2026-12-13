"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { type ReactNode, useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input, Textarea } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { checkHours, days, lengthText, NOTE_MAX, parts, shiftTitle, skillName, type Hours, type HoursProblem, type Skill, type Slot, type Volunteering } from "@/lib/shifts/shifts";
import { dayText } from "@/lib/workspace/time-zone";

import { useLength, useShiftTimes } from "./hooks";

type Actions = {
  setVolunteering: (locale: string, personId: string, input: unknown) => Promise<ActionResult>;
  logHours: (locale: string, personId: string, input: unknown) => Promise<ActionResult>;
  changeHours: (locale: string, hoursId: string, input: unknown) => Promise<ActionResult>;
  deleteHours: (locale: string, hoursId: string) => Promise<ActionResult>;
};

/**
 * A person as a volunteer (decision 0063): their hours in all, their
 * skills and when they are usually free, the shifts they are on next, and
 * their latest hours, which the team can log by hand and change.
 */
export function VolunteeringCard({
  personId,
  volunteering,
  hours,
  more,
  skills,
  timeZone,
  today,
  canWrite,
  actions,
}: {
  personId: string;
  volunteering: Volunteering;
  hours: Hours[];
  more: boolean;
  skills: Skill[];
  timeZone: string;
  today: string;
  canWrite: boolean;
  actions: Actions;
}) {
  const t = useTranslations("App.shifts.volunteering");
  const locale = useLocale();
  const length = useLength();
  const times = useShiftTimes(timeZone);
  const [profile, setProfile] = useState(false);
  const names = new Map(skills.map((s) => [s.id, skillName(s, locale)]));
  const theirSkills = volunteering.skill_ids.map((id) => names.get(id)).filter((n): n is string => !!n);

  return (
    <div className="flex flex-col gap-5 text-[15px]">
      <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] gap-x-4 gap-y-2">
        <dt className="text-muted">{t("total")}</dt>
        <dd className="font-medium tabular-nums">{length(volunteering.minutes)}</dd>
        <dt className="text-muted">{t("skills")}</dt>
        <dd>{theirSkills.length ? theirSkills.join(", ") : <span className="text-muted">{t("noSkills")}</span>}</dd>
        <dt className="text-muted">{t("availability")}</dt>
        <dd>{volunteering.availability.length ? <AvailabilityText slots={volunteering.availability} /> : <span className="text-muted">{t("noAvailability")}</span>}</dd>
      </dl>
      {canWrite && (
        <div>
          <Button size="sm" onClick={() => setProfile(true)}>
            {t("change")}
          </Button>
        </div>
      )}

      <section>
        <h3 className="text-[14.5px] font-medium text-ink/80">{t("upcoming")}</h3>
        {volunteering.upcoming.length === 0 ? (
          <p className="mt-1 text-muted">{t("noUpcoming")}</p>
        ) : (
          <ul role="list" className="mt-1.5 flex flex-col gap-1.5">
            {volunteering.upcoming.map((u) => (
              <li key={u.signup_id} className="flex flex-wrap gap-x-3">
                <Link href={`/app/shifts/${u.shift_id}`} className="font-medium underline-offset-2 hover:underline">
                  {shiftTitle(u, locale)}
                </Link>
                <span className="text-muted">{times(u)}</span>
              </li>
            ))}
          </ul>
        )}
      </section>

      <HoursList
        personId={personId}
        hours={hours}
        today={today}
        canWrite={canWrite}
        actions={actions}
        footer={
          more && (
            <Link href={`/app/contacts/${personId}/volunteer-hours`} className="mt-2 inline-block text-[14.5px] text-muted underline-offset-2 hover:text-ink hover:underline">
              {t("allHours")}
            </Link>
          )
        }
      />

      <Dialog open={profile} onOpenChange={setProfile} title={t("profileTitle")} description={t("profileHint")} className="max-h-[90dvh] max-w-xl overflow-y-auto">
        <ProfileForm personId={personId} volunteering={volunteering} skills={skills} save={actions.setVolunteering} onDone={() => setProfile(false)} />
      </Dialog>
    </div>
  );
}

/**
 * A person's hours, latest first, with logging hours by hand, changing
 * any hours and deleting those logged by hand. On the person page it is
 * their latest 20; their hours page pages through them all.
 */
export function HoursList({
  personId,
  hours,
  today,
  canWrite,
  actions,
  footer,
}: {
  personId: string;
  hours: Hours[];
  today: string;
  canWrite: boolean;
  actions: Pick<Actions, "logHours" | "changeHours" | "deleteHours">;
  footer?: ReactNode;
}) {
  const t = useTranslations("App.shifts.volunteering");
  const [logging, setLogging] = useState<Hours | "new" | null>(null);
  return (
    <section className="text-[15px]">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-[14.5px] font-medium text-ink/80">{t("hours")}</h3>
        {canWrite && (
          <Button size="sm" onClick={() => setLogging("new")}>
            {t("log")}
          </Button>
        )}
      </div>
      {hours.length === 0 ? (
        <p className="mt-1 text-muted">{t("noHours")}</p>
      ) : (
        <ul role="list" className="mt-1.5 flex flex-col divide-y divide-line">
          {hours.map((h) => (
            <HoursRow key={h.id} hours={h} canWrite={canWrite} onChange={() => setLogging(h)} remove={actions.deleteHours} />
          ))}
        </ul>
      )}
      {footer}
      <Dialog open={logging !== null} onOpenChange={(o) => !o && setLogging(null)} title={logging === "new" ? t("logTitle") : t("changeTitle")} description={logging === "new" ? t("logHint") : undefined} className="max-w-lg">
        {logging !== null && (
          <HoursForm personId={personId} hours={logging === "new" ? null : logging} today={today} log={actions.logHours} change={actions.changeHours} onDone={() => setLogging(null)} />
        )}
      </Dialog>
    </section>
  );
}

/** When someone is usually free, by day: "Mon morning, evening · Sat afternoon". */
function AvailabilityText({ slots }: { slots: Slot[] }) {
  const t = useTranslations("App.shifts.volunteering");
  const lines = days
    .map((d) => ({ d, ps: parts.filter((p) => slots.includes(`${d}_${p}` as Slot)) }))
    .filter((x) => x.ps.length)
    .map((x) => `${t(`days.${x.d}`)} ${x.ps.map((p) => t(`parts.${p}`)).join(", ")}`);
  return <>{lines.join(" · ")}</>;
}

function HoursRow({ hours, canWrite, onChange, remove }: { hours: Hours; canWrite: boolean; onChange: () => void; remove: Actions["deleteHours"] }) {
  const t = useTranslations("App.shifts.volunteering");
  const locale = useLocale();
  const format = useFormatter();
  const length = useLength();
  const run = useAction(remove);
  const what = hours.shift_id ? shiftTitle({ title_en: hours.shift_title_en, title_fr: hours.shift_title_fr }, locale) || t("deletedShift") : t("byHand");
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2 first:pt-0 last:pb-0">
      <div className="min-w-0 flex-1">
        <p>
          <span className="font-medium tabular-nums">{length(hours.minutes)}</span>
          <span className="text-muted"> · {dayText(format, hours.worked_on)} · </span>
          {hours.shift_id ? (
            <Link href={`/app/shifts/${hours.shift_id}`} className="underline-offset-2 hover:underline">
              {what}
            </Link>
          ) : (
            <span>{what}</span>
          )}
        </p>
        {hours.note && <p className="mt-0.5 whitespace-pre-line text-ink/80">{hours.note}</p>}
      </div>
      {canWrite && (
        <div className="flex gap-1.5">
          <Button size="sm" variant="ghost" onClick={onChange}>
            {t("changeHours")}
          </Button>
          {!hours.shift_id && (
            <ConfirmButton
              variant="danger-ghost"
              danger
              title={t("deleteTitle")}
              description={t("deleteBody")}
              confirmLabel={t("deleteConfirm")}
              onConfirm={async () => (await run.run([locale, hours.id], t("deleted"))).ok}
            >
              {t("delete")}
            </ConfirmButton>
          )}
        </div>
      )}
    </li>
  );
}

function ProfileForm({ personId, volunteering, skills, save, onDone }: { personId: string; volunteering: Volunteering; skills: Skill[]; save: Actions["setVolunteering"]; onDone: () => void }) {
  const t = useTranslations("App.shifts.volunteering");
  const locale = useLocale();
  const run = useAction(save);
  const [chosen, setChosen] = useState<string[]>(volunteering.skill_ids);
  const [free, setFree] = useState<Slot[]>(volunteering.availability);
  // Archived skills stay with someone who has them, and are not offered otherwise.
  const offered = skills.filter((s) => !s.archived || chosen.includes(s.id));
  const toggle = <T,>(list: T[], v: T, on: boolean) => (on ? [...list, v] : list.filter((x) => x !== v));
  return (
    <form
      className="flex flex-col gap-5 text-[15px]"
      onSubmit={async (e) => {
        e.preventDefault();
        const got = await run.run([locale, personId, { skill_ids: chosen, availability: free }], t("saved"));
        if (got.ok) onDone();
      }}
    >
      <fieldset>
        <legend className="text-[14.5px] font-medium text-ink/80">{t("skills")}</legend>
        {offered.length === 0 ? (
          <p className="mt-1 text-muted">{t("noWorkspaceSkills")}</p>
        ) : (
          <div className="mt-2 flex flex-wrap gap-x-4 gap-y-2">
            {offered.map((s) => (
              <label key={s.id} className="flex items-center gap-2">
                <input type="checkbox" className="size-4 accent-ink" checked={chosen.includes(s.id)} onChange={(e) => setChosen(toggle(chosen, s.id, e.target.checked))} />
                {skillName(s, locale)}
              </label>
            ))}
          </div>
        )}
      </fieldset>
      <fieldset>
        <legend className="text-[14.5px] font-medium text-ink/80">{t("availability")}</legend>
        <table className="mt-2 w-full border-collapse text-left">
          <thead className="text-[14px] text-muted">
            <tr>
              <td />
              {parts.map((p) => (
                <th key={p} scope="col" className="pb-1.5 font-medium">
                  {t(`parts.${p}`)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {days.map((d) => (
              <tr key={d}>
                <th scope="row" className="py-1 pr-3 font-medium">
                  {t(`days.${d}`)}
                </th>
                {parts.map((p) => {
                  const slot = `${d}_${p}` as Slot;
                  return (
                    <td key={p} className="py-1">
                      <input
                        type="checkbox"
                        className="size-4 accent-ink"
                        aria-label={t("slotLabel", { day: t(`days.${d}`), part: t(`parts.${p}`) })}
                        checked={free.includes(slot)}
                        onChange={(e) => setFree(toggle(free, slot, e.target.checked))}
                      />
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </fieldset>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={run.pending}>
          {t("save")}
        </Button>
      </div>
    </form>
  );
}

function HoursForm({
  personId,
  hours,
  today,
  log,
  change,
  onDone,
}: {
  personId: string;
  hours: Hours | null;
  today: string;
  log: Actions["logHours"];
  change: Actions["changeHours"];
  onDone: () => void;
}) {
  const t = useTranslations("App.shifts.volunteering");
  const locale = useLocale();
  const logRun = useAction(log);
  const changeRun = useAction(change);
  const [date, setDate] = useState(hours?.worked_on ?? today);
  const [len, setLen] = useState(hours ? lengthText(hours.minutes) : "");
  const [note, setNote] = useState(hours?.note ?? "");
  const [problems, setProblems] = useState<Partial<Record<HoursProblem, true>>>({});
  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const checked = checkHours({ date, length: len, note }, today);
        if (!checked.ok) return setProblems(checked.problems);
        setProblems({});
        const got = hours ? await changeRun.run([locale, hours.id, checked.body], t("hoursSaved")) : await logRun.run([locale, personId, checked.body], t("hoursLogged"));
        if (got.ok) onDone();
      }}
    >
      <Field label={t("date")} error={problems.date ? t("problems.date") : undefined}>
        {(p) => <Input {...p} type="date" max={today} value={date} onChange={(e) => setDate(e.target.value)} />}
      </Field>
      <Field label={t("length")} hint={t("lengthHint")} error={problems.length ? t("problems.length") : undefined}>
        {(p) => <Input {...p} inputMode="decimal" autoComplete="off" value={len} onChange={(e) => setLen(e.target.value)} />}
      </Field>
      <Field label={t("note")} className="sm:col-span-2" error={problems.note ? t("problems.note") : undefined}>
        {(p) => <Textarea {...p} maxLength={NOTE_MAX} value={note} onChange={(e) => setNote(e.target.value)} />}
      </Field>
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={logRun.pending || changeRun.pending}>
          {hours ? t("saveHours") : t("logSave")}
        </Button>
      </div>
    </form>
  );
}
