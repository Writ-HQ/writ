"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { MAX_ORG_NAME, MAX_ORG_NOTES, MAX_WEBSITE, type OrganisationFormValues } from "@/lib/organisations/organisations";

type Create = (locale: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
type Update = (locale: string, organisationId: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
type Key = keyof OrganisationFormValues;

/**
 * Adding an organisation (organisationId null, through create) or changing
 * one (through update). Every detail but the name may be left empty.
 */
export function OrganisationForm({
  organisationId,
  initial,
  create,
  update,
  cancelHref,
}: {
  organisationId: string | null;
  initial: OrganisationFormValues;
  create?: Create;
  update?: Update;
  cancelHref: string;
}) {
  const t = useTranslations("App.organisations.form");
  const locale = useLocale();
  const router = useRouter();
  const { run, pending } = useAction((l: string, input: unknown) =>
    organisationId && update ? update(l, organisationId, input) : create ? create(l, input) : Promise.resolve<ActionResult<{ id: string }>>({ ok: false, error: "bad_input" }),
  );
  const [values, setValues] = useState(initial);
  const [problems, setProblems] = useState<Partial<Record<Key, string>>>({});
  const set = (key: Key) => (e: { target: { value: string } }) => setValues((v) => ({ ...v, [key]: e.target.value }));

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!values.name.trim()) {
      setProblems({ name: t("nameRequired") });
      return;
    }
    setProblems({});
    const result = await run([locale, values], t("saved"));
    if (!result.ok) {
      const found: Partial<Record<Key, string>> = {};
      for (const field of Object.keys(result.fields ?? {})) {
        if (field in values) found[field as Key] = t(`invalid.${field as Key}`);
      }
      setProblems(found);
      return;
    }
    router.push(`/app/contacts/organisations/${result.data.id}`);
  };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <Field label={t("name")} error={problems.name}>
        {(p) => <Input {...p} value={values.name} onChange={set("name")} maxLength={MAX_ORG_NAME} autoComplete="off" required />}
      </Field>
      <div className="grid gap-5 sm:grid-cols-2">
        <Field label={t("email")} error={problems.email}>
          {(p) => <Input {...p} type="email" value={values.email} onChange={set("email")} maxLength={320} autoComplete="off" />}
        </Field>
        <Field label={t("phone")} error={problems.phone}>
          {(p) => <Input {...p} type="tel" value={values.phone} onChange={set("phone")} maxLength={40} autoComplete="off" />}
        </Field>
      </div>
      <Field label={t("website")} hint={t("websiteHint")} error={problems.website}>
        {(p) => <Input {...p} type="url" value={values.website} onChange={set("website")} maxLength={MAX_WEBSITE} placeholder="https://" autoComplete="off" />}
      </Field>
      <Field label={t("notes")} hint={t("notesHint")} error={problems.notes}>
        {(p) => <Textarea {...p} value={values.notes} onChange={set("notes")} maxLength={MAX_ORG_NOTES} rows={4} />}
      </Field>
      <div className="flex justify-end gap-2">
        <Button onClick={() => router.push(cancelHref)}>{t("cancel")}</Button>
        <Button type="submit" variant="primary" pending={pending}>
          {t("save")}
        </Button>
      </div>
    </form>
  );
}
