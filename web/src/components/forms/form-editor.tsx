"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useForm, useWatch, type Path } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { createBody, MAX_ALT, MAX_INTRO, MAX_NAME, MAX_TAGS, MAX_THANKS, MAX_TITLE, statuses, updateBody, type FormValues } from "@/lib/forms/forms";

const schema = z.object({
  name: z.string().trim().min(1, "required").max(MAX_NAME, "tooLong"),
  title_en: z.string().trim().min(1, "required").max(MAX_TITLE, "tooLong"),
  intro_en: z.string().max(MAX_INTRO, "tooLong"),
  thanks_en: z.string().max(MAX_THANKS, "tooLong"),
  picture_alt_en: z.string().max(MAX_ALT, "tooLong"),
  title_fr: z.string().trim().min(1, "required").max(MAX_TITLE, "tooLong"),
  intro_fr: z.string().max(MAX_INTRO, "tooLong"),
  thanks_fr: z.string().max(MAX_THANKS, "tooLong"),
  picture_alt_fr: z.string().max(MAX_ALT, "tooLong"),
  ask_phone: z.boolean(),
  tag_ids: z.array(z.string()).max(MAX_TAGS, "tooManyTags"),
  status: z.enum(statuses as ["open", "closed"]),
});

// Where the API's field names land in the editor.
const apiFields: Record<string, Path<FormValues>> = {
  name: "name",
  "en.title": "title_en",
  "en.intro": "intro_en",
  "en.thanks": "thanks_en",
  "en.picture_alt": "picture_alt_en",
  "fr.title": "title_fr",
  "fr.intro": "intro_fr",
  "fr.thanks": "thanks_fr",
  "fr.picture_alt": "picture_alt_fr",
  tag_ids: "tag_ids",
  status: "status",
};

/**
 * Making or changing a signup form: the team's name for it, its text in
 * English and French, whether it asks for a phone number, the tags people
 * get when they confirm, and whether it is open. An edit sends only what
 * changed. The consent box's words are fixed (decision 0023) and shown here
 * as people will see them.
 */
export function FormEditor({
  formId,
  initial,
  tags,
  mailReady,
  consent,
  create,
  update,
}: {
  /** Null when making a form. */
  formId: string | null;
  initial: FormValues;
  tags: { id: string; name: string }[];
  /** Whether the workspace's email settings are set; false or unknown keeps a new form closed. */
  mailReady: boolean;
  /** The consent box's words in each language, as the public page shows them. */
  consent: { en: string; fr: string };
  create?: (locale: string, body: unknown) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, formId: string, body: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.forms.editor");
  const ts = useTranslations("App.forms.status");
  const locale = useLocale();
  const router = useRouter();
  const editing = formId !== null;
  const save = useAction(async (l: string, body: unknown) =>
    editing ? update!(l, formId, body).then((r) => (r.ok ? { ok: true as const, data: { id: formId } } : r)) : create!(l, body),
  );
  const form = useForm<FormValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const chosen = useWatch({ control: form.control, name: "tag_ids" });
  const errors = form.formState.errors;
  const msg = (m: string | undefined) => (m ? t(m === "required" || m === "tooLong" || m === "tooManyTags" ? `errors.${m}` : "errors.invalid") : undefined);

  const submit = form.handleSubmit(async (values) => {
    // An edit leaves the status to the page's open and close buttons.
    const body = editing ? updateBody({ ...values, status: initial.status }, initial) : createBody(values);
    if (editing && Object.keys(body).length === 0) return;
    const result = await save.run([locale, body], editing ? t("saved") : t("created"));
    if (result.ok) {
      if (editing) form.reset(values);
      else router.push(`/app/forms/${result.data.id}`);
      return;
    }
    for (const [name, problem] of Object.entries(result.fields ?? {})) {
      const field = apiFields[name];
      if (field) form.setError(field, { message: problem });
    }
  });

  const language = (lang: "en" | "fr") => (
    <Card title={t(`text.${lang}`)} hint={t("textHint")}>
      <div className="flex flex-col gap-4">
        <Field label={t("title")} error={msg(errors[`title_${lang}`]?.message)}>
          {(ids) => <Input maxLength={MAX_TITLE} autoComplete="off" lang={lang} {...ids} {...form.register(`title_${lang}`)} />}
        </Field>
        <Field label={t("intro")} hint={t("introHint")} error={msg(errors[`intro_${lang}`]?.message)}>
          {(ids) => <Textarea rows={8} maxLength={MAX_INTRO} lang={lang} {...ids} {...form.register(`intro_${lang}`)} />}
        </Field>
        <Field label={t("thanks")} hint={t("thanksHint")} error={msg(errors[`thanks_${lang}`]?.message)}>
          {(ids) => <Textarea rows={3} maxLength={MAX_THANKS} lang={lang} {...ids} {...form.register(`thanks_${lang}`)} />}
        </Field>
        {editing && (
          <Field label={t("pictureAlt")} hint={t("pictureAltHint")} error={msg(errors[`picture_alt_${lang}`]?.message)}>
            {(ids) => <Input maxLength={MAX_ALT} autoComplete="off" lang={lang} {...ids} {...form.register(`picture_alt_${lang}`)} />}
          </Field>
        )}
      </div>
    </Card>
  );

  return (
    <form onSubmit={submit} noValidate className="flex max-w-3xl flex-col gap-5">
      <Card title={t("about")}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t("name")} hint={t("nameHint")} error={msg(errors.name?.message)}>
            {(ids) => <Input maxLength={MAX_NAME} autoComplete="off" {...ids} {...form.register("name")} />}
          </Field>
          {!editing && (
            <Field label={t("statusLabel")} hint={mailReady ? t("statusHint") : t("statusNeedsMail")} error={msg(errors.status?.message)}>
              {(ids) => (
                <Select {...ids} {...form.register("status")}>
                  {statuses.map((s) => (
                    <option key={s} value={s} disabled={s === "open" && !mailReady}>
                      {ts(s)}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
          )}
        </div>
      </Card>

      {language("en")}
      {language("fr")}

      <Card title={t("asks")} hint={t("asksHint")}>
        <label className="flex cursor-pointer items-start gap-2.5 text-[13.5px]">
          <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-ink" {...form.register("ask_phone")} />
          <span>
            {t("askPhone")}
            <span className="block text-[12.5px] text-muted">{t("askPhoneHint")}</span>
          </span>
        </label>
        <div className="mt-4 rounded-xl bg-panel px-4 py-3 text-[13px] leading-[1.5]">
          <p className="font-medium">{t("consentTitle")}</p>
          <p className="mt-1 text-muted">{t("consentHint")}</p>
          <p className="mt-2" lang="en">
            {consent.en}
          </p>
          <p className="mt-1" lang="fr">
            {consent.fr}
          </p>
        </div>
      </Card>

      <Card title={t("tags")} hint={t("tagsHint")}>
        {tags.length === 0 ? (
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
        {errors.tag_ids && <p className="mt-2 text-[12.5px] text-bad">{msg(errors.tag_ids.message ?? errors.tag_ids.root?.message)}</p>}
      </Card>

      <div className="flex justify-end gap-2">
        {!editing && <Button onClick={() => router.push("/app/forms")}>{t("cancel")}</Button>}
        <Button type="submit" variant="primary" pending={save.pending} disabled={editing && !form.formState.isDirty}>
          {editing ? t("save") : t("create")}
        </Button>
      </div>
    </form>
  );
}
