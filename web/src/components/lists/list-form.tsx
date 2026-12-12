"use client";

import { useLocale, useTranslations } from "next-intl";
import { useId, useMemo } from "react";
import { useFieldArray, useForm, useWatch, type Control } from "react-hook-form";

import { Button } from "@/components/app/button";
import { Field, Input, Select } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  formPathOf,
  formToFilter,
  MAX_FILTER_FIELDS,
  MAX_NAME,
  sameFilter,
  summarizeFilter,
  type FilterFormValues,
  type FilterProblem,
  type ListFilter,
  type Words,
} from "@/lib/lists/lists";
import { consentChannels, consentStatuses, languages, type CustomField, type Tag } from "@/lib/people/people";
import { districtName, type District } from "@/lib/places/places";

type Values = FilterFormValues & { name: string };

/**
 * A list's name and who is in it, in plain words, for making a list or
 * changing one. What it will match is said as a sentence while choices are
 * made; who matches shows on the list's page once it is saved (the API
 * cannot try a filter without saving it).
 */
export function ListForm({
  listId,
  initialName,
  initial,
  savedFilter,
  dropped,
  tags,
  fields,
  ridings = [],
  create,
  update,
}: {
  /** null when making a list. */
  listId: string | null;
  initialName: string;
  initial: FilterFormValues;
  /** The filter as saved, to send only what changed; null when making a list. */
  savedFilter: ListFilter | null;
  /** Whether the saved filter named tags or fields deleted since (saving removes them). */
  dropped: boolean;
  tags: Tag[];
  fields: CustomField[];
  /** The ridings the list may be limited to (decision 0075); empty where Writ has no boundaries. */
  ridings?: District[];
  create?: (locale: string, input: { name: unknown; filter: unknown }) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, listId: string, input: { name?: unknown; filter?: unknown }) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.listForm");
  const tl = useTranslations("App.languages");
  const tc = useTranslations("App.consent.channels");
  const locale = useLocale();
  const router = useRouter();
  const editing = listId !== null;
  const save = useAction(async (l: string, input: { name?: string; filter?: ListFilter }) =>
    editing ? update!(l, listId, input).then((r) => (r.ok ? { ok: true as const, data: { id: listId } } : r)) : create!(l, { name: input.name, filter: input.filter }),
  );
  const form = useForm<Values>({ defaultValues: { ...initial, name: initialName } });
  const conditions = useFieldArray({ control: form.control, name: "fields" });
  const channel = useWatch({ control: form.control, name: "consent_channel" });
  const errors = form.formState.errors;

  const problemText = (p: FilterProblem | string | undefined, path?: string): string | undefined => {
    if (!p) return undefined;
    if (path === "postal_prefix" && p === "invalid") return t("errors.postalInvalid");
    if (path?.endsWith(".field_id") && p === "required") return t("errors.fieldRequired");
    if (p === "required" || p === "invalid" || p === "tooLong" || p === "tooMany" || p === "repeated") return t(`errors.${p}`);
    return t("errors.invalid");
  };

  const submit = form.handleSubmit(async (values) => {
    const name = values.name.trim();
    if (!name) return form.setError("name", { message: "nameRequired" });
    if ([...name].length > MAX_NAME) return form.setError("name", { message: "nameTooLong" });
    const built = formToFilter(values, fields);
    if (!built.ok) {
      for (const [path, problem] of Object.entries(built.problems)) form.setError(path as keyof Values, { message: problem });
      return;
    }
    const input: { name?: string; filter?: ListFilter } = {};
    if (!editing || name !== initialName) input.name = name;
    if (!editing || dropped || !sameFilter(built.filter, savedFilter ?? {})) input.filter = built.filter;
    if (editing && !input.name && !input.filter) return;

    const result = await save.run([locale, input], editing ? t("saved") : t("created"));
    if (!result.ok) {
      for (const [apiField, problem] of Object.entries(result.fields ?? {})) {
        const path = formPathOf(apiField);
        if (path === "name") form.setError("name", { message: "nameTaken" });
        else if (path) form.setError(path as keyof Values, { message: problem });
      }
      return;
    }
    if (editing) form.reset({ ...values, name });
    else router.push(`/app/contacts/lists/${result.data.id}`);
  });

  const nameError = errors.name?.message;
  const fieldError = (path: string) => {
    const parts = path.split(".");
    let node: unknown = errors;
    for (const p of parts) node = (node as Record<string, unknown> | undefined)?.[p];
    return problemText((node as { message?: string } | undefined)?.message, path);
  };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-6">
      <Field label={t("name")} hint={t("nameHint")} error={nameError ? t(`errors.${nameError as "nameRequired"}`) : undefined}>
        {(ids) => <Input maxLength={MAX_NAME} autoComplete="off" {...ids} {...form.register("name")} />}
      </Field>

      {/* A legend is not a flex item: it sits above the fieldset's
          content, so the hint must not be pulled up into it. */}
      <fieldset className="flex flex-col gap-5">
        <legend className="mb-1 text-[13px] font-semibold">{t("who")}</legend>
        <p className="text-[12.5px] text-muted">{t("whoHint")}</p>
        {dropped && <p className="rounded-lg bg-warning/10 px-3 py-2 text-[13px] text-ink/80">{t("dropped")}</p>}

        <Group title={t("place")}>
          <Field label={t("city")} hint={t("cityHint")} error={fieldError("city")}>
            {(ids) => <Input maxLength={100} autoComplete="off" {...ids} {...form.register("city")} />}
          </Field>
          <Field label={t("postalPrefix")} hint={t("postalPrefixHint")} error={fieldError("postal_prefix")}>
            {(ids) => <Input maxLength={8} autoComplete="off" className="uppercase" {...ids} {...form.register("postal_prefix")} />}
          </Field>
          {(ridings.length > 0 || initial.district_id) && (
            <Field label={t("riding")} hint={t("ridingHint")} error={fieldError("district_id")}>
              {(ids) => (
                <Select {...ids} {...form.register("district_id")}>
                  <option value="">{t("anyRiding")}</option>
                  {initial.district_id && !ridings.some((d) => d.id === initial.district_id) && <option value={initial.district_id}>{t("savedRiding")}</option>}
                  {[...ridings]
                    .sort((a, b) => districtName(a, locale).localeCompare(districtName(b, locale), locale))
                    .map((d) => (
                      <option key={d.id} value={d.id}>
                        {districtName(d, locale)}
                      </option>
                    ))}
                </Select>
              )}
            </Field>
          )}
        </Group>

        <Group>
          <Field label={t("language")} error={fieldError("language")}>
            {(ids) => (
              <Select {...ids} {...form.register("language")}>
                <option value="">{t("any")}</option>
                {languages.map((l) => (
                  <option key={l} value={l}>
                    {tl(l)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </Group>

        <Group title={t("consent")}>
          <Field label={t("consentChannel")} error={fieldError("consent_channel")}>
            {(ids) => (
              <Select {...ids} {...form.register("consent_channel")}>
                <option value="">{t("any")}</option>
                {consentChannels.map((c) => (
                  <option key={c} value={c}>
                    {tc(c)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          {channel && (
            <Field label={t("consentStatus")}>
              {(ids) => (
                <Select {...ids} {...form.register("consent_status")}>
                  {consentStatuses.map((s) => (
                    <option key={s} value={s}>
                      {t(`consentStatuses.${s}`)}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
          )}
        </Group>

        <div className="flex flex-col gap-1.5">
          <p className="text-[13px] font-medium text-ink/80">{t("tags")}</p>
          {tags.length ? (
            <>
              <p className="text-[12.5px] text-muted">{t("tagsHint")}</p>
              <div className="flex max-h-48 flex-wrap gap-2 overflow-y-auto">
                {tags.map((tag) => (
                  <label
                    key={tag.id}
                    className="flex cursor-pointer items-center gap-2 rounded-full bg-ink/[0.04] px-3 py-1 text-[13px] has-[:checked]:bg-accent-soft has-[:checked]:text-accent-deep"
                  >
                    <input type="checkbox" value={tag.id} className="accent-current" {...form.register("tag_ids")} />
                    {tag.name}
                  </label>
                ))}
              </div>
              {fieldError("tag_ids") && <p className="text-[12.5px] text-bad">{fieldError("tag_ids")}</p>}
            </>
          ) : (
            <p className="text-[12.5px] text-muted">{t("noTags")}</p>
          )}
        </div>

        <Group title={t("reach")}>
          <Field label={t("hasEmail")}>
            {(ids) => (
              <Select {...ids} {...form.register("has_email")}>
                <option value="">{t("any")}</option>
                <option value="yes">{t("hasEmailYes")}</option>
                <option value="no">{t("hasEmailNo")}</option>
              </Select>
            )}
          </Field>
          <Field label={t("hasPhone")}>
            {(ids) => (
              <Select {...ids} {...form.register("has_phone")}>
                <option value="">{t("any")}</option>
                <option value="yes">{t("hasPhoneYes")}</option>
                <option value="no">{t("hasPhoneNo")}</option>
              </Select>
            )}
          </Field>
        </Group>

        {fields.length > 0 && (
          <div className="flex flex-col gap-3">
            <div>
              <p className="text-[13px] font-medium text-ink/80">{t("fields")}</p>
              <p className="text-[12.5px] text-muted">{t("fieldsHint")}</p>
            </div>
            {conditions.fields.map((row, i) => (
              <FieldCondition
                key={row.id}
                index={i}
                control={form.control}
                fields={fields}
                register={form.register}
                fieldError={fieldError}
                onRemove={() => conditions.remove(i)}
              />
            ))}
            {conditions.fields.length < MAX_FILTER_FIELDS && (
              <div>
                <Button size="sm" onClick={() => conditions.append({ field_id: "", value: "" })}>
                  {t("addField")}
                </Button>
              </div>
            )}
          </div>
        )}
      </fieldset>

      <Summary control={form.control} tags={tags} fields={fields} ridings={ridings} editing={editing} />

      <div className="flex justify-end gap-2">
        {!editing && <Button onClick={() => router.push("/app/contacts/lists")}>{t("cancel")}</Button>}
        <Button type="submit" variant="primary" pending={save.pending} disabled={editing && !form.formState.isDirty && !dropped}>
          {editing ? t("save") : t("create")}
        </Button>
      </div>
    </form>
  );
}

/** A few choices under a heading, such as "Where they live". */
function Group({ title, children }: { title?: string; children: React.ReactNode }) {
  const id = useId();
  return (
    <div role="group" aria-labelledby={title ? id : undefined} className="flex flex-col gap-2">
      {title && (
        <p id={id} className="text-[12.5px] font-semibold text-ink/70">
          {title}
        </p>
      )}
      <div className="grid gap-4 sm:grid-cols-2">{children}</div>
    </div>
  );
}

/** One "custom field is this value" condition: the value's control suits the field's kind. */
function FieldCondition({
  index,
  control,
  fields,
  register,
  fieldError,
  onRemove,
}: {
  index: number;
  control: Control<Values>;
  fields: CustomField[];
  register: ReturnType<typeof useForm<Values>>["register"];
  fieldError: (path: string) => string | undefined;
  onRemove: () => void;
}) {
  const t = useTranslations("App.listForm");
  const fieldId = useWatch({ control, name: `fields.${index}.field_id` });
  const field = fields.find((f) => f.id === fieldId);
  const valuePath = `fields.${index}.value` as const;
  return (
    <div className="grid items-start gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
      <Field label={t("field")} error={fieldError(`fields.${index}.field_id`)}>
        {(ids) => (
          <Select {...ids} {...register(`fields.${index}.field_id`)}>
            <option value="">{t("chooseField")}</option>
            {fields.map((f) => (
              <option key={f.id} value={f.id}>
                {f.label}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t("value")} error={fieldError(valuePath)}>
        {(ids) =>
          field?.kind === "choice" || field?.kind === "yes_no" ? (
            <Select {...ids} {...register(valuePath)}>
              <option value="">{t("choose")}</option>
              {field.kind === "yes_no" ? (
                <>
                  <option value="yes">{t("yes")}</option>
                  <option value="no">{t("no")}</option>
                </>
              ) : (
                field.options.map((o) => (
                  <option key={o} value={o}>
                    {o}
                  </option>
                ))
              )}
            </Select>
          ) : (
            <Input
              type={field?.kind === "date" ? "date" : "text"}
              inputMode={field?.kind === "number" ? "decimal" : undefined}
              maxLength={1000}
              autoComplete="off"
              disabled={!field}
              {...ids}
              {...register(valuePath)}
            />
          )
        }
      </Field>
      <Button size="sm" variant="ghost" className="sm:mt-[26px]" aria-label={t("removeFieldLabel", { number: index + 1 })} onClick={onRemove}>
        {t("removeField")}
      </Button>
    </div>
  );
}

/** What the list will match, as one sentence, while the choices are made. */
function Summary({
  control,
  tags,
  fields,
  ridings,
  editing,
}: {
  control: Control<Values>;
  tags: Tag[];
  fields: CustomField[];
  ridings: District[];
  editing: boolean;
}) {
  const t = useTranslations("App.listForm");
  const words = useTranslations("App.lists.describe") as unknown as Words;
  const locale = useLocale();
  const values = useWatch({ control }) as Values;
  const sentence = useMemo(() => {
    // Parts not yet valid (a field with no value) are left out of the sentence.
    const lenient: FilterFormValues = { ...values, fields: (values.fields ?? []).filter((c) => c.field_id && c.value) };
    const built = formToFilter(lenient, fields);
    const districts = new Map(ridings.map((d) => [d.id, districtName(d, locale)]));
    return built.ok ? summarizeFilter(built.filter, { tags, fields, districts }, words, locale) : null;
  }, [values, tags, fields, ridings, words, locale]);
  return (
    <div className="rounded-xl bg-panel px-4 py-3" aria-live="polite">
      <p className="text-[12px] font-medium text-faint">{t("preview")}</p>
      {sentence && <p className="mt-1 text-[14px] text-ink">{sentence}</p>}
      <p className="mt-1 text-[12.5px] text-muted">{editing ? t("previewAfterSave") : t("previewAfter")}</p>
    </div>
  );
}
