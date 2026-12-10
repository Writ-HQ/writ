"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { NAME_MAX, skillName, SKILLS_MAX, type Skill } from "@/lib/shifts/shifts";

type Actions = {
  create: (locale: string, input: unknown) => Promise<ActionResult>;
  update: (locale: string, input: unknown) => Promise<ActionResult>;
};

/**
 * The skills the workspace asks volunteers for (decision 0063), each named
 * in English, French or both. A skill is archived, never deleted: shifts
 * and people that have it keep it, and it is not offered for new ones.
 */
export function SkillSettings({ skills, actions }: { skills: Skill[]; actions: Actions }) {
  const t = useTranslations("App.shifts.skills");
  const locale = useLocale();
  const [editing, setEditing] = useState<Skill | "new" | null>(null);
  const live = skills.filter((s) => !s.archived).length;
  return (
    <div className="flex flex-col gap-4 text-[13.5px]">
      {skills.length === 0 ? (
        <p className="text-muted">{t("none")}</p>
      ) : (
        <ul role="list" className="flex flex-col divide-y divide-line">
          {skills.map((s) => (
            <li key={s.id} className="flex flex-wrap items-center gap-3 py-2.5 first:pt-0 last:pb-0">
              <p className="min-w-0 flex-1 font-medium">
                {skillName(s, locale)}
                {s.archived && <span className="ml-2 rounded-full bg-panel px-2 py-0.5 text-[12px] font-normal text-muted">{t("archived")}</span>}
              </p>
              <Button size="sm" variant="ghost" onClick={() => setEditing(s)} aria-label={t("editLabel", { name: skillName(s, locale) })}>
                {t("edit")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {live < SKILLS_MAX && (
        <div>
          <Button variant="primary" onClick={() => setEditing("new")}>
            {t("add")}
          </Button>
        </div>
      )}
      <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)} title={editing === "new" ? t("addTitle") : t("editTitle")} className="max-w-lg">
        {editing !== null && <SkillForm skill={editing === "new" ? null : editing} actions={actions} onDone={() => setEditing(null)} />}
      </Dialog>
    </div>
  );
}

function SkillForm({ skill, actions, onDone }: { skill: Skill | null; actions: Actions; onDone: () => void }) {
  const t = useTranslations("App.shifts.skills");
  const locale = useLocale();
  const create = useAction(actions.create);
  const update = useAction(actions.update);
  const [nameEn, setNameEn] = useState(skill?.name_en ?? "");
  const [nameFr, setNameFr] = useState(skill?.name_fr ?? "");
  const [archived, setArchived] = useState(skill?.archived ?? false);
  const [problem, setProblem] = useState(false);
  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const en = nameEn.trim();
        const fr = nameFr.trim();
        if ((!en && !fr) || [...en].length > NAME_MAX || [...fr].length > NAME_MAX) return setProblem(true);
        setProblem(false);
        const body = { name_en: en || null, name_fr: fr || null };
        const got = skill ? await update.run([locale, { id: skill.id, archived, body }], t("saved"), { conflict: t("tooMany") }) : await create.run([locale, body], t("added"), { conflict: t("tooMany") });
        if (got.ok) onDone();
      }}
    >
      <Field label={t("nameEn")} error={problem ? t("problem") : undefined}>
        {(p) => <Input {...p} lang="en" maxLength={NAME_MAX} value={nameEn} onChange={(e) => setNameEn(e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("nameFr")}>{(p) => <Input {...p} lang="fr" maxLength={NAME_MAX} value={nameFr} onChange={(e) => setNameFr(e.target.value)} autoComplete="off" />}</Field>
      {skill && (
        <label className="flex items-start gap-2 sm:col-span-2">
          <input type="checkbox" className="mt-0.5 size-4 accent-ink" checked={archived} onChange={(e) => setArchived(e.target.checked)} />
          <span>
            <span className="font-medium">{t("archive")}</span>
            <span className="block text-[12.5px] text-muted">{t("archiveHint")}</span>
          </span>
        </label>
      )}
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={create.pending || update.pending}>
          {skill ? t("save") : t("addSave")}
        </Button>
      </div>
    </form>
  );
}
