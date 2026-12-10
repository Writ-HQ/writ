"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input, Select } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { checkType, NAME_MAX, termMonths, termValue, typeName, TYPES_MAX, type MembershipType, type TypeProblem } from "@/lib/memberships/memberships";

import { typeHint } from "./membership-form";

type Actions = {
  create: (locale: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
  update: (locale: string, input: unknown) => Promise<ActionResult>;
};

/**
 * The workspace's membership types (decision 0062): a name in English,
 * French or both, a term and an optional price. A type is archived, never
 * deleted: it takes no new members and keeps those it has. Its term is
 * fixed once anyone has been a member.
 */
export function TypeSettings({ types, actions }: { types: MembershipType[]; actions: Actions }) {
  const t = useTranslations("App.memberships.types");
  const locale = useLocale();
  const [editing, setEditing] = useState<MembershipType | "new" | null>(null);
  return (
    <div className="flex flex-col gap-4 text-[13.5px]">
      {types.length === 0 ? (
        <p className="text-muted">{t("none")}</p>
      ) : (
        <ul role="list" className="flex flex-col divide-y divide-line">
          {types.map((y) => (
            <li key={y.id} className="flex flex-wrap items-center gap-3 py-2.5 first:pt-0 last:pb-0">
              <div className="min-w-0 flex-1">
                <p className="font-medium">
                  {typeName(y, locale)}
                  {y.archived && <span className="ml-2 rounded-full bg-panel px-2 py-0.5 text-[12px] font-normal text-muted">{t("archived")}</span>}
                </p>
                <p className="text-[12.5px] text-muted">
                  <TypeLine type={y} /> · {t("members", { count: y.members })}
                </p>
              </div>
              <Button size="sm" variant="ghost" onClick={() => setEditing(y)} aria-label={t("editLabel", { name: typeName(y, locale) })}>
                {t("edit")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {types.length < TYPES_MAX && (
        <div>
          <Button variant="primary" onClick={() => setEditing("new")}>
            {t("add")}
          </Button>
        </div>
      )}
      <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)} title={editing === "new" ? t("addTitle") : t("editTitle")} className="max-w-lg">
        {editing !== null && <TypeForm type={editing === "new" ? null : editing} actions={actions} onDone={() => setEditing(null)} />}
      </Dialog>
    </div>
  );
}

function TypeLine({ type }: { type: MembershipType }) {
  const t = useTranslations("App.memberships");
  const locale = useLocale();
  return <>{typeHint(t, type, locale)}</>;
}

function TypeForm({ type, actions, onDone }: { type: MembershipType | null; actions: Actions; onDone: () => void }) {
  const t = useTranslations("App.memberships");
  const locale = useLocale();
  const create = useAction(actions.create);
  const update = useAction(actions.update);
  const [nameEn, setNameEn] = useState(type?.name_en ?? "");
  const [nameFr, setNameFr] = useState(type?.name_fr ?? "");
  const [term, setTerm] = useState(termValue(type ? type.term_months : 12));
  const [price, setPrice] = useState(type?.price_cents != null ? (type.price_cents / 100).toFixed(2) : "");
  const [archived, setArchived] = useState(type?.archived ?? false);
  const [problems, setProblems] = useState<Partial<Record<"name" | "price", TypeProblem>>>({});
  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const checked = checkType({ nameEn, nameFr, term, price });
        if (!checked.ok) return setProblems(checked.problems);
        setProblems({});
        const words = { conflict: t("types.termLocked") };
        const got = type
          ? await update.run([locale, { id: type.id, archived, body: checked.body }], t("types.saved"), words)
          : await create.run([locale, checked.body], t("types.added"), { conflict: t("types.tooMany") });
        if (got.ok) onDone();
      }}
    >
      <Field label={t("types.nameEn")} error={problems.name ? t("types.problems.name") : undefined}>
        {(p) => <Input {...p} lang="en" maxLength={NAME_MAX} value={nameEn} onChange={(e) => setNameEn(e.target.value)} autoComplete="off" />}
      </Field>
      <Field label={t("types.nameFr")}>{(p) => <Input {...p} lang="fr" maxLength={NAME_MAX} value={nameFr} onChange={(e) => setNameFr(e.target.value)} autoComplete="off" />}</Field>
      <Field label={t("types.term")} hint={type && type.members > 0 ? t("types.termHint") : undefined}>
        {(p) => (
          <Select {...p} value={term} onChange={(e) => setTerm(e.target.value)}>
            {termMonths.map((m) => (
              <option key={termValue(m)} value={termValue(m)}>
                {m === null ? t("terms.life") : t("terms.months", { count: m })}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t("types.price")} hint={t("types.priceHint")} error={problems.price ? t(`types.problems.${problems.price}`) : undefined}>
        {(p) => <Input {...p} inputMode="decimal" autoComplete="off" value={price} onChange={(e) => setPrice(e.target.value)} />}
      </Field>
      {type && (
        <label className="flex items-start gap-2 sm:col-span-2">
          <input type="checkbox" className="mt-0.5 size-4 accent-ink" checked={archived} onChange={(e) => setArchived(e.target.checked)} />
          <span>
            <span className="font-medium">{t("types.archive")}</span>
            <span className="block text-[12.5px] text-muted">{t("types.archiveHint")}</span>
          </span>
        </label>
      )}
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={create.pending || update.pending}>
          {type ? t("types.save") : t("types.addSave")}
        </Button>
      </div>
    </form>
  );
}
