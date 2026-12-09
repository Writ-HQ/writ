"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  checkField,
  fieldKinds,
  MAX_FIELDS,
  MAX_LABEL,
  optionsFromText,
  optionsToText,
  type FieldProblems,
} from "@/lib/people/fields";
import type { CustomField, CustomFieldKind } from "@/lib/people/people";

import { SettingsCard } from "./settings-card";

type Save = (locale: string, values: { label: string; kind: string; options: string[] }) => Promise<ActionResult>;
type Update = (locale: string, id: string, values: { label: string; options?: string[] }) => Promise<ActionResult>;
type Remove = (locale: string, id: string) => Promise<ActionResult>;

/**
 * The workspace's custom fields (decision 0014): what they are called,
 * what kind of answer each takes, and a choice field's choices. A field's
 * kind is fixed when it is made. Owners and admins only.
 */
export function CustomFieldSettings({
  headingId,
  fields,
  create,
  update,
  remove,
}: {
  headingId: string;
  fields: CustomField[];
  create: Save;
  update: Update;
  remove: Remove;
}) {
  const t = useTranslations("App.settings.fields");
  const c = useTranslations("App.settings");
  const locale = useLocale();
  const doRemove = useAction(remove);
  // The field being edited, "new" for one being added, or null.
  const [open, setOpen] = useState<CustomField | "new" | null>(null);
  const full = fields.length >= MAX_FIELDS;

  return (
    <SettingsCard
      headingId={headingId}
      title={t("title")}
      body={t("body")}
      action={
        <Button variant="primary" size="sm" disabled={full} onClick={() => setOpen("new")}>
          {t("add")}
        </Button>
      }
    >
      {fields.length === 0 ? (
        <p className="text-[13.5px] text-muted">{t("empty")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line rounded-xl ring-1 ring-line">
          {fields.map((f) => (
            <li key={f.id} className="flex flex-wrap items-center justify-between gap-3 px-3 py-2.5 text-[13.5px]">
              <span className="min-w-0">
                <span className="block truncate font-medium">{f.label}</span>
                <span className="block truncate text-[12.5px] text-muted">
                  {t(`kinds.${f.kind}`)}
                  {f.kind === "choice" && ` · ${f.options.join(", ")}`}
                </span>
              </span>
              <span className="flex shrink-0 gap-1">
                <Button size="sm" variant="ghost" onClick={() => setOpen(f)}>
                  {c("edit")}
                </Button>
                <ConfirmButton
                  variant="danger-ghost"
                  title={t("deleteTitle", { label: f.label })}
                  description={t("deleteBody")}
                  confirmLabel={c("delete")}
                  danger
                  onConfirm={async () => (await doRemove.run([locale, f.id], t("deleted"))).ok}
                >
                  {c("delete")}
                </ConfirmButton>
              </span>
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-[12.5px] text-muted">{full ? t("full", { max: MAX_FIELDS }) : t("count", { count: fields.length, max: MAX_FIELDS })}</p>

      <Dialog
        open={open !== null}
        onOpenChange={(o) => !o && setOpen(null)}
        title={open === "new" || open === null ? t("addTitle") : t("editTitle", { label: open.label })}
      >
        {open !== null && (
          <FieldForm
            key={open === "new" ? "new" : open.id}
            field={open === "new" ? null : open}
            onDone={() => setOpen(null)}
            create={create}
            update={update}
          />
        )}
      </Dialog>
    </SettingsCard>
  );
}

function FieldForm({ field, onDone, create, update }: { field: CustomField | null; onDone: () => void; create: Save; update: Update }) {
  const t = useTranslations("App.settings.fields");
  const c = useTranslations("App.settings");
  const locale = useLocale();
  const doCreate = useAction(create);
  const doUpdate = useAction(update);
  const [label, setLabel] = useState(field?.label ?? "");
  const [kind, setKind] = useState<CustomFieldKind>(field?.kind ?? "text");
  const [optionsText, setOptionsText] = useState(optionsToText(field?.options ?? []));
  const [problems, setProblems] = useState<FieldProblems>({});
  const words = { conflict: field ? t("conflictEdit") : t("conflictAdd") };

  const submit = async () => {
    const options = optionsFromText(optionsText);
    const found = checkField({ label, kind, options });
    setProblems(found);
    if (Object.keys(found).length) return;
    const result = field
      ? await doUpdate.run([locale, field.id, { label: label.trim(), ...(kind === "choice" ? { options } : {}) }], t("saved"), words)
      : await doCreate.run([locale, { label: label.trim(), kind, options }], t("added"), words);
    if (result.ok) onDone();
  };

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <Field label={t("label")} error={problems.label && t(`problems.label.${problems.label}`, { max: MAX_LABEL })}>
        {(ids) => <Input {...ids} autoFocus value={label} onChange={(e) => setLabel(e.target.value)} maxLength={MAX_LABEL} />}
      </Field>
      <Field label={t("kind")} hint={field ? t("kindFixed") : undefined}>
        {(ids) => (
          <Select {...ids} value={kind} disabled={field !== null} onChange={(e) => setKind(e.target.value as CustomFieldKind)}>
            {fieldKinds.map((k) => (
              <option key={k} value={k}>
                {t(`kinds.${k}`)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {kind === "choice" && (
        <Field label={t("options")} hint={t("optionsHint")} error={problems.options && t(`problems.options.${problems.options}`)}>
          {(ids) => <Textarea {...ids} rows={5} value={optionsText} onChange={(e) => setOptionsText(e.target.value)} />}
        </Field>
      )}
      <div className="flex justify-end gap-2">
        <Button onClick={onDone}>{c("cancel")}</Button>
        <Button type="submit" variant="primary" pending={doCreate.pending || doUpdate.pending}>
          {field ? c("save") : t("create")}
        </Button>
      </div>
    </form>
  );
}
