"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent, type ReactNode } from "react";
import { toast } from "sonner";

import { Button, buttonStyles } from "@/components/app/button";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  answers,
  commissioners,
  EMAIL_MAX,
  informations,
  levels,
  NAME_MAX,
  NOTES_MAX,
  notifiedHows,
  suggestion,
  TEXT_MAX,
  TITLE_MAX,
  type Answer,
  type Breach,
  type Commissioner,
  type Level,
  type NotifiedHow,
} from "@/lib/breaches/breaches";

// The forms of a breach record (decision 0070). Each step saves only what
// changed; an emptied date or choice is cleared. The API checks the rest.

type Body = Record<string, unknown>;
type Update = (locale: string, id: string, body: Body) => Promise<ActionResult>;
type Report = (locale: string, body: Body) => Promise<ActionResult<{ id: string }>>;
type Simple = (locale: string, id: string) => Promise<ActionResult>;
type DraftMailing = (locale: string, body: Body) => Promise<ActionResult<{ id: string }>>;

const checkbox = "mt-0.5 size-4 shrink-0 accent-ink";

/** What changed between the record and the form, as a PATCH body. */
export function changes(before: Body, after: Body, clearable: readonly string[]): Body {
  const body: Body = {};
  const clear: string[] = [];
  for (const [key, value] of Object.entries(after)) {
    const was = before[key];
    if (JSON.stringify(was ?? null) === JSON.stringify(value ?? null)) continue;
    if ((value === "" || value === null) && clearable.includes(key)) {
      if (was !== null && was !== undefined && was !== "") clear.push(key);
      continue;
    }
    body[key] = value;
  }
  if (clear.length) body.clear = clear;
  return body;
}

function useSave(id: string, update: Update) {
  const t = useTranslations("App.breaches.fields");
  const locale = useLocale();
  const router = useRouter();
  const { run, pending } = useAction(update);
  const save = async (body: Body) => {
    if (Object.keys(body).length === 0) {
      toast.success(t("saved"));
      return;
    }
    const result = await run([locale, id, body], t("saved"));
    if (result.ok) router.refresh();
  };
  return { save, pending };
}

function SaveRow({ pending, disabled }: { pending: boolean; disabled?: boolean }) {
  const t = useTranslations("App.breaches.fields");
  return (
    <div className="flex justify-end">
      <Button type="submit" variant="primary" pending={pending} disabled={disabled}>
        {t("save")}
      </Button>
    </div>
  );
}

function Choices<T extends string>({
  legend,
  values,
  chosen,
  onChange,
  label,
  disabled,
}: {
  legend: string;
  values: readonly T[];
  chosen: readonly T[];
  onChange: (next: T[]) => void;
  label: (v: T) => string;
  disabled?: boolean;
}) {
  return (
    <fieldset className="flex flex-col gap-2" disabled={disabled}>
      <legend className="mb-1 text-[13px] font-medium text-ink/80">{legend}</legend>
      <div className="grid gap-1.5 sm:grid-cols-2">
        {values.map((v) => (
          <label key={v} className="flex cursor-pointer items-start gap-2 text-[13.5px]">
            <input
              type="checkbox"
              className={checkbox}
              checked={chosen.includes(v)}
              onChange={(e) => onChange(e.target.checked ? [...chosen, v] : chosen.filter((c) => c !== v))}
            />
            <span>{label(v)}</span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

function OneOf<T extends string>({
  label,
  hint,
  value,
  values,
  name,
  onChange,
  disabled,
}: {
  label: string;
  hint?: string;
  value: T | "";
  values: readonly T[];
  name: (v: T) => string;
  onChange: (v: T | "") => void;
  disabled?: boolean;
}) {
  const t = useTranslations("App.breaches.fields");
  return (
    <Field label={label} hint={hint}>
      {(ids) => (
        <Select {...ids} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value as T | "")}>
          <option value="">{t("notChosen")}</option>
          {values.map((v) => (
            <option key={v} value={v}>
              {name(v)}
            </option>
          ))}
        </Select>
      )}
    </Field>
  );
}

/** Anyone on the team reports a possible breach. Owners go to it; others are thanked. */
export function ReportForm({ report, today, opensRecord }: { report: Report; today: string; opensRecord: boolean }) {
  const t = useTranslations("App.breaches.new");
  const locale = useLocale();
  const router = useRouter();
  const { run, pending } = useAction(report);
  const [title, setTitle] = useState("");
  const [circumstances, setCircumstances] = useState("");
  const [discovered, setDiscovered] = useState(today);
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [sent, setSent] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const problems: Record<string, string> = {};
    if (!title.trim() || title.trim().length > TITLE_MAX) problems.title = t("titleInvalid");
    if (!discovered) problems.discovered_on = t("dayInvalid");
    if (from && to && to < from) problems.occurred_to = t("periodInvalid");
    setErrors(problems);
    if (Object.keys(problems).length) return;
    const body: Body = { title: title.trim(), discovered_on: discovered };
    if (circumstances.trim()) body.circumstances = circumstances;
    if (from) body.occurred_from = from;
    if (to) body.occurred_to = to;
    const result = await run([locale, body]);
    if (!result.ok) {
      if (result.fields?.title) setErrors({ title: t("titleInvalid") });
      if (result.fields?.occurred_to) setErrors({ occurred_to: t("periodInvalid") });
      return;
    }
    if (opensRecord) router.push(`/app/settings/breaches/${result.data.id}`);
    else setSent(true);
  };

  if (sent) {
    return (
      <div className="rounded-[20px] bg-white p-6 ring-1 ring-line">
        <h2 className="text-[16px] font-semibold">{t("thanksTitle")}</h2>
        <p className="mt-1 text-[13.5px] text-muted">{t("thanksBody")}</p>
        <div className="mt-4 flex gap-2">
          <Link href="/app/settings" className={buttonStyles({})}>
            ← {t("metaTitle")}
          </Link>
          <Button
            onClick={() => {
              setSent(false);
              setTitle("");
              setCircumstances("");
              setFrom("");
              setTo("");
            }}
          >
            {t("another")}
          </Button>
        </div>
      </div>
    );
  }
  return (
    <form onSubmit={submit} noValidate className="flex max-w-2xl flex-col gap-4 rounded-[20px] bg-white p-6 ring-1 ring-line">
      <Field label={t("titleLabel")} hint={t("titleHint")} error={errors.title}>
        {(ids) => <Input {...ids} value={title} maxLength={TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />}
      </Field>
      <Field label={t("circumstances")} hint={t("circumstancesHint")}>
        {(ids) => <Textarea {...ids} value={circumstances} maxLength={TEXT_MAX} onChange={(e) => setCircumstances(e.target.value)} />}
      </Field>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t("discoveredOn")} error={errors.discovered_on}>
          {(ids) => <Input {...ids} type="date" value={discovered} onChange={(e) => setDiscovered(e.target.value)} />}
        </Field>
        <Field label={t("occurredFrom")} hint={t("optional")}>
          {(ids) => <Input {...ids} type="date" value={from} onChange={(e) => setFrom(e.target.value)} />}
        </Field>
        <Field label={t("occurredTo")} hint={t("optional")} error={errors.occurred_to}>
          {(ids) => <Input {...ids} type="date" value={to} onChange={(e) => setTo(e.target.value)} />}
        </Field>
      </div>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("submit")}
        </Button>
      </div>
    </form>
  );
}

/** Step 1: what happened, and when. */
export function DetailsForm({ breach, update, locked }: { breach: Breach; update: Update; locked: boolean }) {
  const t = useTranslations("App.breaches.fields");
  const { save, pending } = useSave(breach.id, update);
  const initial = {
    title: breach.title,
    circumstances: breach.circumstances,
    occurred_from: breach.occurred_from ?? "",
    occurred_to: breach.occurred_to ?? "",
    discovered_on: breach.discovered_on,
  };
  const [v, setV] = useState(initial);
  const set = (k: keyof typeof initial) => (e: { target: { value: string } }) => setV({ ...v, [k]: e.target.value });
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void save(changes(initial, v, ["occurred_from", "occurred_to"]));
      }}
    >
      <fieldset disabled={locked} className="flex flex-col gap-4">
        <Field label={t("title")}>{(ids) => <Input {...ids} value={v.title} maxLength={TITLE_MAX} onChange={set("title")} />}</Field>
        <Field label={t("circumstances")} hint={t("circumstancesHint")}>
          {(ids) => <Textarea {...ids} value={v.circumstances} maxLength={TEXT_MAX} onChange={set("circumstances")} />}
        </Field>
        <div className="grid gap-4 sm:grid-cols-3">
          <Field label={t("occurredFrom")}>{(ids) => <Input {...ids} type="date" value={v.occurred_from} onChange={set("occurred_from")} />}</Field>
          <Field label={t("occurredTo")}>{(ids) => <Input {...ids} type="date" value={v.occurred_to} onChange={set("occurred_to")} />}</Field>
          <Field label={t("discoveredOn")}>{(ids) => <Input {...ids} type="date" required value={v.discovered_on} onChange={set("discovered_on")} />}</Field>
        </div>
      </fieldset>
      {!locked && <SaveRow pending={pending} />}
    </form>
  );
}

export type ExportChoice = { id: string; label: string };

/** Step 2: what information, how many people, and the export that leaked. */
export function AffectedForm({ breach, update, locked, exports }: { breach: Breach; update: Update; locked: boolean; exports: ExportChoice[] }) {
  const t = useTranslations("App.breaches");
  const { save, pending } = useSave(breach.id, update);
  const initial = {
    information: breach.information,
    information_notes: breach.information_notes,
    people_count: breach.people_count === null ? "" : String(breach.people_count),
    people_count_exact: breach.people_count_exact,
    export_id: breach.export?.id ?? "",
  };
  const [v, setV] = useState(initial);
  const [countError, setCountError] = useState<string | undefined>();
  const choices = breach.export && !exports.some((e) => e.id === breach.export?.id) ? [{ id: breach.export.id, label: breach.export.id }, ...exports] : exports;
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        const count = v.people_count.trim();
        if (count !== "" && !/^\d+$/.test(count)) {
          setCountError(t("fields.peopleCountInvalid"));
          return;
        }
        setCountError(undefined);
        const toNumber = (s: string) => (s === "" ? "" : Number(s));
        void save(
          changes(
            { ...initial, people_count: toNumber(initial.people_count) },
            { ...v, people_count: toNumber(count) },
            ["people_count", "export_id"],
          ),
        );
      }}
    >
      <fieldset disabled={locked} className="flex flex-col gap-4">
        <Choices
          legend={t("fields.information")}
          values={informations}
          chosen={v.information}
          onChange={(information) => setV({ ...v, information: informations.filter((i) => information.includes(i)) })}
          label={(i) => t(`informations.${i}`)}
        />
        <Field label={t("fields.informationNotes")}>
          {(ids) => <Textarea {...ids} value={v.information_notes} maxLength={NOTES_MAX} onChange={(e) => setV({ ...v, information_notes: e.target.value })} />}
        </Field>
        <div className="grid items-end gap-4 sm:grid-cols-2">
          <Field label={t("fields.peopleCount")} error={countError}>
            {(ids) => <Input {...ids} inputMode="numeric" value={v.people_count} onChange={(e) => setV({ ...v, people_count: e.target.value })} />}
          </Field>
          <label className="flex cursor-pointer items-start gap-2 pb-2 text-[13.5px]">
            <input type="checkbox" className={checkbox} checked={v.people_count_exact} onChange={(e) => setV({ ...v, people_count_exact: e.target.checked })} />
            <span>{t("fields.peopleCountExact")}</span>
          </label>
        </div>
        <Field label={t("fields.export")} hint={t("fields.exportHint")}>
          {(ids) => (
            <Select {...ids} value={v.export_id} onChange={(e) => setV({ ...v, export_id: e.target.value })}>
              <option value="">{t("fields.exportNone")}</option>
              {choices.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.label}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </fieldset>
      {!locked && <SaveRow pending={pending} />}
    </form>
  );
}

/** Step 3: the questions, Writ's suggestion and the owner's decision. */
export function AssessmentForm({ breach, update, locked }: { breach: Breach; update: Update; locked: boolean }) {
  const t = useTranslations("App.breaches");
  const { save, pending } = useSave(breach.id, update);
  const initial: {
    encrypted: Answer | "";
    recovered: Answer | "";
    malicious: Answer | "";
    sensitivity: Level | "";
    misuse_likelihood: Level | "";
    real_risk: boolean | null;
    assessment_notes: string;
  } = {
    encrypted: breach.encrypted ?? "",
    recovered: breach.recovered ?? "",
    malicious: breach.malicious ?? "",
    sensitivity: breach.sensitivity ?? "",
    misuse_likelihood: breach.misuse_likelihood ?? "",
    real_risk: breach.real_risk,
    assessment_notes: breach.assessment_notes,
  };
  const [v, setV] = useState(initial);
  const hint = suggestion({
    information: breach.information,
    encrypted: v.encrypted || null,
    recovered: v.recovered || null,
    malicious: v.malicious || null,
    sensitivity: v.sensitivity || null,
    misuse_likelihood: v.misuse_likelihood || null,
  });
  const decision = v.real_risk === null ? "undecided" : v.real_risk ? "yes" : "no";
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void save(changes(initial, v, ["encrypted", "recovered", "malicious", "sensitivity", "misuse_likelihood", "real_risk"]));
      }}
    >
      <fieldset disabled={locked} className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-3">
          {(["encrypted", "recovered", "malicious"] as const).map((k) => (
            <OneOf<Answer> key={k} label={t(`fields.${k}`)} value={v[k]} values={answers} name={(a) => t(`answers.${a}`)} onChange={(a) => setV({ ...v, [k]: a })} />
          ))}
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <OneOf<Level>
            label={t("fields.sensitivity")}
            hint={t("fields.sensitivityHint")}
            value={v.sensitivity}
            values={levels}
            name={(l) => t(`levels.${l}`)}
            onChange={(l) => setV({ ...v, sensitivity: l })}
          />
          <OneOf<Level>
            label={t("fields.likelihood")}
            hint={t("fields.likelihoodHint")}
            value={v.misuse_likelihood}
            values={levels}
            name={(l) => t(`levels.${l}`)}
            onChange={(l) => setV({ ...v, misuse_likelihood: l })}
          />
        </div>
        <p
          role="status"
          className={`rounded-xl px-4 py-3 text-[13.5px] leading-[1.55] ${hint === "likely" ? "bg-bad/[0.06] text-ink" : "bg-panel text-ink/80"}`}
        >
          {t(`suggestion.${hint}`)}
        </p>
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 text-[13px] font-medium text-ink/80">{t("fields.decision")}</legend>
          {(["yes", "no", "undecided"] as const).map((d) => (
            <label key={d} className="flex cursor-pointer items-start gap-2 text-[13.5px]">
              <input
                type="radio"
                name={`decision-${breach.id}`}
                className={checkbox}
                checked={decision === d}
                onChange={() => setV({ ...v, real_risk: d === "undecided" ? null : d === "yes" })}
              />
              <span>{t(d === "yes" ? "fields.decisionYes" : d === "no" ? "fields.decisionNo" : "fields.decisionUndecided")}</span>
            </label>
          ))}
        </fieldset>
        <Field label={t("fields.assessmentNotes")}>
          {(ids) => <Textarea {...ids} value={v.assessment_notes} maxLength={TEXT_MAX} onChange={(e) => setV({ ...v, assessment_notes: e.target.value })} />}
        </Field>
      </fieldset>
      {!locked && <SaveRow pending={pending} />}
    </form>
  );
}

/** Step 4: what was done, and whom the workspace told. */
export function NotifyForm({ breach, update, locked, suggested }: { breach: Breach; update: Update; locked: boolean; suggested: Commissioner }) {
  const t = useTranslations("App.breaches");
  const { save, pending } = useSave(breach.id, update);
  const initial: {
    steps_taken: string;
    commissioner: Commissioner | "";
    commissioner_reported_on: string;
    people_notified_on: string;
    notified_how: NotifiedHow[];
    contact_name: string;
    contact_email: string;
  } = {
    steps_taken: breach.steps_taken,
    commissioner: breach.commissioner ?? "",
    commissioner_reported_on: breach.commissioner_reported_on ?? "",
    people_notified_on: breach.people_notified_on ?? "",
    notified_how: breach.notified_how,
    contact_name: breach.contact_name,
    contact_email: breach.contact_email,
  };
  const [v, setV] = useState(initial);
  const [emailError, setEmailError] = useState<string | undefined>();
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        const email = v.contact_email.trim();
        if (email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
          setEmailError(t("fields.emailInvalid"));
          return;
        }
        setEmailError(undefined);
        void save(changes(initial, { ...v, contact_email: email }, ["commissioner", "commissioner_reported_on", "people_notified_on"]));
      }}
    >
      <fieldset disabled={locked} className="flex flex-col gap-4">
        <Field label={t("fields.stepsTaken")} hint={t("fields.stepsTakenHint")}>
          {(ids) => <Textarea {...ids} value={v.steps_taken} maxLength={TEXT_MAX} onChange={(e) => setV({ ...v, steps_taken: e.target.value })} />}
        </Field>
        <OneOf<Commissioner>
          label={t("fields.commissioner")}
          hint={t("fields.commissionerSuggested", { name: t(`commissioners.${suggested}`) })}
          value={v.commissioner}
          values={commissioners}
          name={(c) => t(`commissioners.${c}`)}
          onChange={(c) => setV({ ...v, commissioner: c })}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t("fields.commissionerReportedOn")}>
            {(ids) => (
              <Input
                {...ids}
                type="date"
                value={v.commissioner_reported_on}
                disabled={v.commissioner === "none"}
                onChange={(e) => setV({ ...v, commissioner_reported_on: e.target.value })}
              />
            )}
          </Field>
          <Field label={t("fields.peopleNotifiedOn")}>
            {(ids) => <Input {...ids} type="date" value={v.people_notified_on} onChange={(e) => setV({ ...v, people_notified_on: e.target.value })} />}
          </Field>
        </div>
        <Choices
          legend={t("fields.notifiedHow")}
          values={notifiedHows}
          chosen={v.notified_how}
          onChange={(how) => setV({ ...v, notified_how: notifiedHows.filter((h) => how.includes(h)) })}
          label={(h) => t(`notifiedHows.${h}`)}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t("fields.contactName")}>
            {(ids) => <Input {...ids} value={v.contact_name} maxLength={NAME_MAX} onChange={(e) => setV({ ...v, contact_name: e.target.value })} />}
          </Field>
          <Field label={t("fields.contactEmail")} error={emailError}>
            {(ids) => <Input {...ids} type="email" value={v.contact_email} maxLength={EMAIL_MAX} onChange={(e) => setV({ ...v, contact_email: e.target.value })} />}
          </Field>
        </div>
      </fieldset>
      {!locked && <SaveRow pending={pending} />}
    </form>
  );
}

export type NoticeText = { subject: string; body: string };

/** The notice to the people affected, to copy or to start a mailing draft from. */
export function NoticeDraft({
  en,
  fr,
  name,
  listId,
  draft,
  canDraft,
}: {
  en: NoticeText;
  fr: NoticeText;
  name: string;
  listId: string | null;
  draft: DraftMailing;
  canDraft: boolean;
}) {
  const t = useTranslations("App.breaches.notice");
  const locale = useLocale();
  const [texts, setTexts] = useState({ en, fr });
  const [made, setMade] = useState<string | null>(null);
  const { run, pending } = useAction(draft);
  const copy = async (lang: "en" | "fr") => {
    try {
      await navigator.clipboard.writeText(`${texts[lang].subject}\n\n${texts[lang].body}`);
      toast.success(t("copied"));
    } catch {
      // The browser refused the clipboard; the text can still be selected.
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <p className="text-[13px] text-muted">{t("hint")}</p>
      <div className="grid gap-4 lg:grid-cols-2">
        {(["en", "fr"] as const).map((lang) => (
          <div key={lang} lang={lang} className="flex flex-col gap-3 rounded-xl p-4 ring-1 ring-line">
            <div className="flex items-center justify-between">
              <h3 className="text-[13.5px] font-semibold">{t(lang === "en" ? "english" : "french")}</h3>
              <Button size="sm" onClick={() => void copy(lang)}>
                {t("copy")}
              </Button>
            </div>
            <Field label={t("subject")}>
              {(ids) => <Input {...ids} value={texts[lang].subject} maxLength={200} onChange={(e) => setTexts({ ...texts, [lang]: { ...texts[lang], subject: e.target.value } })} />}
            </Field>
            <Field label={t("body")}>
              {(ids) => (
                <Textarea
                  {...ids}
                  className="min-h-72"
                  value={texts[lang].body}
                  onChange={(e) => setTexts({ ...texts, [lang]: { ...texts[lang], body: e.target.value } })}
                />
              )}
            </Field>
          </div>
        ))}
      </div>
      {canDraft && (
        <div className="flex flex-col gap-2 rounded-xl bg-panel px-4 py-3 text-[13px] text-ink/80">
          <p>{t("draftWarning")}</p>
          <div className="flex flex-wrap gap-2">
            {made ? (
              <Link href={`/app/email/${made}`} className={buttonStyles({ variant: "primary", size: "sm" })}>
                {t("openMailing")}
              </Link>
            ) : (
              <Button
                size="sm"
                variant="primary"
                pending={pending}
                onClick={async () => {
                  const result = await run([locale, { name, en: texts.en, fr: texts.fr, ...(listId ? { list_id: listId } : {}) }], t("drafted"));
                  if (result.ok) setMade(result.data.id);
                }}
              >
                {t("draft")}
              </Button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/** Step 5: what is still missing, and closing or reopening. */
export function CloseControls({ breach, missing, close, reopen, closedBy }: { breach: Breach; missing: string[]; close: Simple; reopen: Simple; closedBy: ReactNode }) {
  const t = useTranslations("App.breaches.close");
  const locale = useLocale();
  const router = useRouter();
  const closing = useAction(close);
  const reopening = useAction(reopen);
  if (breach.status === "closed") {
    return (
      <div className="flex flex-col gap-3 text-[13.5px]">
        <p>{closedBy}</p>
        <p className="text-muted">{t("closedNote")}</p>
        <div>
          <Button
            pending={reopening.pending}
            onClick={async () => {
              if ((await reopening.run([locale, breach.id], t("reopened"))).ok) router.refresh();
            }}
          >
            {t("reopen")}
          </Button>
        </div>
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      {missing.length === 0 ? (
        <p>{t("ready")}</p>
      ) : (
        <div>
          <p>{t("missingIntro")}</p>
          <ul className="mt-1 list-disc pl-5 text-muted">
            {missing.map((m) => (
              <li key={m}>{t(`missing.${m}` as Parameters<typeof t>[0])}</li>
            ))}
          </ul>
        </div>
      )}
      <div>
        <Button
          variant="primary"
          disabled={missing.length > 0}
          pending={closing.pending}
          onClick={async () => {
            if ((await closing.run([locale, breach.id], t("closed"))).ok) router.refresh();
          }}
        >
          {t("submit")}
        </Button>
      </div>
    </div>
  );
}
