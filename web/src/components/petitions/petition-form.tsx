"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { Tag } from "@/lib/people/people";
import {
  ADDRESSED_TO_MAX,
  checkPetition,
  petitionForm,
  STATEMENT_MAX,
  TAGS_MAX,
  TITLE_MAX,
  type Petition,
  type PetitionForm as Form,
  type PetitionProblem,
} from "@/lib/petitions/petitions";
import { isTimeZone, zoneName } from "@/lib/workspace/time-zone";

const none = async (): Promise<ActionResult<never>> => badInput;

type Props = {
  /** The petition to change; null for a new one. */
  petition: Petition | null;
  tags: Tag[];
  timeZone: string;
  create?: (locale: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  onDone?: () => void;
};

/**
 * A petition: its title and statement in English, French or both, whom it
 * is addressed to, a goal, what its page asks for and shows, the tags given
 * to those who sign, and when it closes. Once anyone has signed, the text
 * cannot change (the API refuses), so the form says so and leaves it be.
 */
export function PetitionForm({ petition, tags, timeZone, create, update, onDone }: Props) {
  const t = useTranslations("App.petitions.form");
  const tc = useTranslations("App.clock");
  const locale = useLocale();
  const router = useRouter();
  const make = useAction<[string, unknown], { id: string }>(create ?? none);
  const change = useAction<[string, string, unknown], null>(update ?? none);
  const [f, setF] = useState<Form>(() => petitionForm(petition, timeZone));
  const [problems, setProblems] = useState<Partial<Record<PetitionProblem, true>>>({});
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((was) => ({ ...was, [k]: v }));
  const error = (p: PetitionProblem) => (problems[p] ? t(`problems.${p}`) : undefined);
  const fixed = !!petition && petition.signatures > 0;

  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const checked = checkPetition(f, timeZone);
        if (!checked.ok) return setProblems(checked.problems);
        setProblems({});
        if (petition) {
          const got = await change.run([locale, petition.id, checked.body], t("saved"), { conflict: t("textFixed") });
          if (got.ok) onDone?.();
        } else {
          const got = await make.run([locale, checked.body], t("added"));
          if (got.ok) router.push(`/app/petitions/${got.data.id}`);
        }
      }}
    >
      {fixed && <p className="rounded-[10px] bg-panel px-3.5 py-2.5 text-[13px] text-ink/80 sm:col-span-2">{t("textFixedHint")}</p>}
      <Field label={t("titleEn")} error={error("title")}>
        {(p) => <Input {...p} lang="en" disabled={fixed} maxLength={TITLE_MAX} value={f.titleEn} onChange={(e) => set("titleEn", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("titleFr")}>
        {(p) => <Input {...p} lang="fr" disabled={fixed} maxLength={TITLE_MAX} value={f.titleFr} onChange={(e) => set("titleFr", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("statementEn")} hint={t("statementHint")} error={error("statement")}>
        {(p) => (
          <Textarea {...p} lang="en" rows={8} disabled={fixed} maxLength={STATEMENT_MAX} value={f.statementEn} onChange={(e) => set("statementEn", e.target.value)} />
        )}
      </Field>
      <Field label={t("statementFr")}>
        {(p) => (
          <Textarea {...p} lang="fr" rows={8} disabled={fixed} maxLength={STATEMENT_MAX} value={f.statementFr} onChange={(e) => set("statementFr", e.target.value)} />
        )}
      </Field>
      <Field label={t("addressedTo")} hint={t("addressedToHint")} error={error("addressedTo")}>
        {(p) => <Input {...p} disabled={fixed} maxLength={ADDRESSED_TO_MAX} value={f.addressedTo} onChange={(e) => set("addressedTo", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("goal")} hint={t("goalHint")} error={error("goal")}>
        {(p) => <Input {...p} inputMode="numeric" value={f.goal} onChange={(e) => set("goal", e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("closesOn")} hint={t("closesHint")} error={error("closes")}>
        {(p) => <Input {...p} type="date" value={f.closesOn} onChange={(e) => set("closesOn", e.target.value)} />}
      </Field>
      <Field label={t("closesAt")}>{(p) => <Input {...p} type="time" value={f.closesAt} onChange={(e) => set("closesAt", e.target.value)} />}</Field>

      <fieldset className="flex flex-col gap-3 sm:col-span-2">
        <legend className="text-[13px] font-medium text-ink/80">{t("page")}</legend>
        {(["showCount", "askPostalCode", "askComment"] as const).map((k) => (
          <label key={k} className="flex items-start gap-2 text-[13.5px]">
            <input type="checkbox" className="mt-0.5 size-4 accent-ink" checked={f[k]} onChange={(e) => set(k, e.target.checked)} />
            <span>
              <span className="font-medium">{t(`${k}.label`)}</span>
              <span className="block text-[12.5px] text-muted">{t(`${k}.hint`)}</span>
            </span>
          </label>
        ))}
      </fieldset>

      {tags.length > 0 && (
        <fieldset className="sm:col-span-2">
          <legend className="text-[13px] font-medium text-ink/80">{t("tags")}</legend>
          <p className="mt-1 text-[12.5px] text-muted">{t("tagsHint", { max: TAGS_MAX })}</p>
          <div className="mt-2 flex flex-wrap gap-x-4 gap-y-2 text-[13.5px]">
            {tags.map((tag) => (
              <label key={tag.id} className="flex items-center gap-2">
                <input
                  type="checkbox"
                  className="size-4 accent-ink"
                  checked={f.tagIds.includes(tag.id)}
                  onChange={(e) => set("tagIds", e.target.checked ? [...f.tagIds, tag.id] : f.tagIds.filter((x) => x !== tag.id))}
                />
                {tag.name}
              </label>
            ))}
          </div>
          {problems.tags && <p className="mt-1.5 text-[12.5px] text-bad">{t("problems.tags", { max: TAGS_MAX })}</p>}
        </fieldset>
      )}

      <p className="text-[12.5px] text-muted sm:col-span-2">{t("timeZone", { zone: isTimeZone(timeZone) ? tc(`zones.${zoneName(timeZone)}`) : timeZone })}</p>
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={make.pending || change.pending}>
          {petition ? t("save") : t("add")}
        </Button>
      </div>
    </form>
  );
}
