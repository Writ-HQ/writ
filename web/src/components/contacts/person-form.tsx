"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { useFieldArray, useForm, useWatch, type Path } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { Field, Input, Select } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  addressIsEmpty,
  emptyAddress,
  languages,
  MAX_EMAILS,
  MAX_NAME,
  MAX_PHONES,
  personRequest,
  phoneKinds,
  toAddressInput,
  type AddressFormValues,
  type CustomField,
  type PersonFormValues,
  type Tag,
} from "@/lib/people/people";

import { AddressFields, addressSchema } from "./address-fields";

type Values = PersonFormValues & { address: AddressFormValues };

const schema = z.object({
  first_name: z.string().max(MAX_NAME, "tooLong"),
  last_name: z.string().max(MAX_NAME, "tooLong"),
  language: z.enum(languages as ["en", "fr", "unknown"]),
  emails: z.array(z.object({ value: z.union([z.literal(""), z.email("invalid").max(320)]) })).max(MAX_EMAILS),
  phones: z
    .array(z.object({ number: z.string().trim().refine((n) => n === "" || /^\+?[\d\s().-]{7,25}$/.test(n), "invalid"), kind: z.enum(phoneKinds as ["mobile", "home", "work", "other"]) }))
    .max(MAX_PHONES),
  tag_ids: z.array(z.string()),
  fields: z.record(z.string(), z.string()),
  address: z.custom<AddressFormValues>(),
});

/**
 * Adding or editing a person. Adding can also give them an address;
 * editing changes their address from the person page instead (moving them,
 * or their whole household). An edit sends only what changed.
 */
export function PersonForm({
  personId,
  initial,
  fields,
  tags: initialTags,
  canManageTags,
  create,
  update,
  createTag,
}: {
  /** Null when adding someone. */
  personId: string | null;
  initial: PersonFormValues;
  fields: CustomField[];
  tags: Tag[];
  canManageTags: boolean;
  create: (locale: string, body: unknown, address: unknown) => Promise<ActionResult<{ id: string }>>;
  update: (locale: string, personId: string, body: unknown) => Promise<ActionResult>;
  createTag: (locale: string, name: string) => Promise<ActionResult<Tag>>;
}) {
  const t = useTranslations("App.personForm");
  const tl = useTranslations("App.languages");
  const tk = useTranslations("App.person.phoneKinds");
  const locale = useLocale();
  const router = useRouter();
  const [tags, setTags] = useState(initialTags);
  const [withAddress, setWithAddress] = useState(false);
  const adding = personId === null;

  const save = useAction(async (l: string, body: unknown, address: unknown) => (adding ? create(l, body, address) : update(l, personId, body).then((r) => (r.ok ? { ok: true as const, data: { id: personId } } : r))));
  const newTag = useAction(createTag);

  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { ...initial, address: emptyAddress } });
  const emails = useFieldArray({ control: form.control, name: "emails" });
  const phones = useFieldArray({ control: form.control, name: "phones" });
  const errors = form.formState.errors;
  const chosen = useWatch({ control: form.control, name: "tag_ids" });
  const country = useWatch({ control: form.control, name: "address.country" });

  const submit = form.handleSubmit(async (values) => {
    let address: ReturnType<typeof toAddressInput> | null = null;
    if (adding && withAddress && !addressIsEmpty(values.address)) {
      const checked = addressSchema.safeParse(values.address);
      if (!checked.success) {
        for (const issue of checked.error.issues) form.setError(`address.${String(issue.path[0])}` as Path<Values>, { message: issue.message });
        return;
      }
      address = toAddressInput(values.address);
    }
    const request = personRequest(values, fields, adding ? undefined : initial);
    if (!request.ok) {
      for (const id of request.badFields) form.setError(`fields.${id}`, { message: "invalid" });
      return;
    }
    if (!adding && Object.keys(request.body).length === 0) {
      router.push(`/app/contacts/${personId}`);
      return;
    }
    const result = await save.run([locale, request.body, address], adding ? t("added") : t("saved"));
    if (result.ok) router.push(`/app/contacts/${result.data.id}`);
    else for (const [name, problem] of Object.entries(result.fields ?? {})) {
      if (name in values) form.setError(name as Path<Values>, { message: problem });
    }
  });

  const [tagName, setTagName] = useState("");
  const addTag = async () => {
    const name = tagName.trim();
    if (!name) return;
    const result = await newTag.run([locale, name]);
    if (!result.ok) return;
    setTags((all) => [...all, result.data].sort((a, b) => a.name.localeCompare(b.name, locale)));
    form.setValue("tag_ids", [...form.getValues("tag_ids"), result.data.id], { shouldDirty: true });
    setTagName("");
  };

  const msg = (m: string | undefined) => (m ? (m === "tooLong" ? t("tooLong") : m === "required" ? t("required") : t("invalid")) : undefined);

  return (
    <form onSubmit={submit} noValidate className="mt-6 flex max-w-3xl flex-col gap-5">
      <Card title={t("about")}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t("firstName")} error={msg(errors.first_name?.message)}>
            {(ids) => <Input autoComplete="off" {...ids} {...form.register("first_name")} />}
          </Field>
          <Field label={t("lastName")} error={msg(errors.last_name?.message)}>
            {(ids) => <Input autoComplete="off" {...ids} {...form.register("last_name")} />}
          </Field>
          <Field label={t("language")} hint={t("languageHint")}>
            {(ids) => (
              <Select {...ids} {...form.register("language")}>
                {languages.map((l) => (
                  <option key={l} value={l}>
                    {tl(l)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </div>
      </Card>

      <Card title={t("reach")} hint={t("reachHint")}>
        <div className="flex flex-col gap-3">
          {emails.fields.map((f, i) => (
            <div key={f.id} className="flex items-end gap-2">
              <Field label={i === 0 ? t("mainEmail") : t("otherEmail")} error={msg(errors.emails?.[i]?.value?.message)} className="flex-1">
                {(ids) => <Input type="email" autoComplete="off" {...ids} {...form.register(`emails.${i}.value`)} />}
              </Field>
              <Button variant="ghost" onClick={() => emails.remove(i)} aria-label={t("removeEmail")}>
                {t("remove")}
              </Button>
            </div>
          ))}
          {emails.fields.length < MAX_EMAILS && (
            <div>
              <Button size="sm" onClick={() => emails.append({ value: "" })}>
                {t("addEmail")}
              </Button>
            </div>
          )}
          {phones.fields.map((f, i) => (
            <div key={f.id} className="flex items-end gap-2">
              <Field label={i === 0 ? t("mainPhone") : t("otherPhone")} error={msg(errors.phones?.[i]?.number?.message)} className="flex-1">
                {(ids) => <Input type="tel" autoComplete="off" {...ids} {...form.register(`phones.${i}.number`)} />}
              </Field>
              <Field label={t("phoneKind")} className="w-32">
                {(ids) => (
                  <Select {...ids} {...form.register(`phones.${i}.kind`)}>
                    {phoneKinds.map((k) => (
                      <option key={k} value={k}>
                        {tk(k)}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
              <Button variant="ghost" onClick={() => phones.remove(i)} aria-label={t("removePhone")}>
                {t("remove")}
              </Button>
            </div>
          ))}
          {phones.fields.length < MAX_PHONES && (
            <div>
              <Button size="sm" onClick={() => phones.append({ number: "", kind: "mobile" })}>
                {t("addPhone")}
              </Button>
            </div>
          )}
        </div>
      </Card>

      {adding && (
        <Card title={t("address")} hint={t("addressHint")}>
          {withAddress ? (
            <AddressFields register={form.register} errors={errors.address as never} prefix="address" country={country} />
          ) : (
            <div>
              <Button size="sm" onClick={() => setWithAddress(true)}>
                {t("addAddress")}
              </Button>
            </div>
          )}
        </Card>
      )}

      <Card title={t("tags")}>
        {tags.length === 0 && !canManageTags ? (
          <p className="text-[13.5px] text-muted">{t("noTags")}</p>
        ) : (
          <fieldset>
            <legend className="sr-only">{t("tags")}</legend>
            <div className="flex flex-wrap gap-2">
              {tags.map((tag) => {
                const on = chosen.includes(tag.id);
                return (
                  <label
                    key={tag.id}
                    className={`flex cursor-pointer items-center gap-1.5 rounded-full px-3 py-1 text-[13px] ring-1 transition-colors has-focus-visible:ring-2 has-focus-visible:ring-accent/40 ${on ? "bg-accent-soft text-accent-deep ring-accent-bright" : "bg-white text-ink/70 ring-line hover:bg-panel"}`}
                  >
                    <input type="checkbox" value={tag.id} className="sr-only" {...form.register("tag_ids")} />
                    {tag.name}
                  </label>
                );
              })}
            </div>
          </fieldset>
        )}
        {canManageTags && (
          <div className="mt-4 flex max-w-sm gap-2">
            <Input
              value={tagName}
              onChange={(e) => setTagName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  void addTag();
                }
              }}
              maxLength={50}
              placeholder={t("newTag")}
              aria-label={t("newTag")}
            />
            <Button onClick={() => void addTag()} pending={newTag.pending}>
              {t("createTag")}
            </Button>
          </div>
        )}
      </Card>

      {fields.length > 0 && (
        <Card title={t("fields")}>
          <div className="grid gap-4 sm:grid-cols-2">
            {fields.map((f) => (
              <Field key={f.id} label={f.label} error={errors.fields?.[f.id] ? t(`badField.${f.kind}`) : undefined}>
                {(ids) =>
                  f.kind === "yes_no" ? (
                    <Select {...ids} {...form.register(`fields.${f.id}`)}>
                      <option value="">{t("notSet")}</option>
                      <option value="yes">{t("yes")}</option>
                      <option value="no">{t("no")}</option>
                    </Select>
                  ) : f.kind === "choice" ? (
                    <Select {...ids} {...form.register(`fields.${f.id}`)}>
                      <option value="">{t("notSet")}</option>
                      {f.options.map((o) => (
                        <option key={o} value={o}>
                          {o}
                        </option>
                      ))}
                    </Select>
                  ) : (
                    <Input
                      type={f.kind === "date" ? "date" : "text"}
                      inputMode={f.kind === "number" ? "decimal" : undefined}
                      maxLength={f.kind === "text" ? 1000 : undefined}
                      autoComplete="off"
                      {...ids}
                      {...form.register(`fields.${f.id}`)}
                    />
                  )
                }
              </Field>
            ))}
          </div>
        </Card>
      )}

      <div className="flex justify-end gap-2">
        <Button onClick={() => router.push(adding ? "/app/contacts" : `/app/contacts/${personId}`)}>{t("cancel")}</Button>
        <Button type="submit" variant="primary" pending={save.pending}>
          {adding ? t("create") : t("save")}
        </Button>
      </div>
    </form>
  );
}
