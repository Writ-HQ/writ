"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useForm, type Path } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Field, Input, Textarea } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { BODY_MAX, langs, NAME_MAX, SUBJECT_MAX, versionProblems } from "@/lib/email/email";
import { hasVersion, templateCreateBody, templateUpdateBody, type TemplateFormValues } from "@/lib/email/templates";

import { UseTemplateButton } from "./template-actions";
import { useMailAction } from "./use-mail-action";

const oneLine = (s: string) => !/[\r\n]/.test(s);
const schema = z
  .object({
    name: z.string().trim().min(1, "required").max(NAME_MAX, "tooLong"),
    en_subject: z.string().max(SUBJECT_MAX, "tooLong").refine(oneLine, "oneLine"),
    en_body: z.string().max(BODY_MAX, "tooLong"),
    fr_subject: z.string().max(SUBJECT_MAX, "tooLong").refine(oneLine, "oneLine"),
    fr_body: z.string().max(BODY_MAX, "tooLong"),
  })
  .strict()
  .superRefine((v, ctx) => {
    for (const [path, code] of Object.entries(versionProblems(v))) ctx.addIssue({ code: "custom", path: [path], message: code });
    if (!hasVersion(v)) ctx.addIssue({ code: "custom", path: ["en_subject"], message: "noVersion" });
  });

type Actions = {
  create: (locale: string, body: unknown) => Promise<ActionResult<{ id: string }>>;
  update: (locale: string, id: string, body: unknown) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  start: (locale: string, id: string, name: unknown) => Promise<ActionResult<{ id: string }>>;
};

/**
 * Writing a template (decision 0050): a new one (templateId null) or one
 * being edited, with starting a mailing from it and deleting it beside.
 * Changing a template never changes the mailings started from it.
 */
export function TemplateEditor({ templateId, initial, actions }: { templateId: string | null; initial: TemplateFormValues; actions: Actions }) {
  const t = useTranslations("App.email.form");
  const tt = useTranslations("App.email.templates");
  const locale = useLocale();
  const router = useRouter();
  const editing = templateId !== null;
  const save = useMailAction(
    async (l: string, body: unknown) =>
      editing ? actions.update(l, templateId, body).then((r) => (r.ok ? { ok: true as const, data: { id: templateId } } : r)) : actions.create(l, body),
    "template",
  );
  const remove = useMailAction(actions.remove, "delete");
  const form = useForm<TemplateFormValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const errors = form.formState.errors;
  const dirty = form.formState.isDirty;
  const msg = (m: string | undefined) => {
    if (!m) return undefined;
    if (m === "noVersion") return tt("noVersion");
    return t(m === "required" || m === "tooLong" || m === "oneLine" ? `errors.${m}` : "errors.invalid");
  };

  const submit = form.handleSubmit(async (values) => {
    const body = editing ? templateUpdateBody(values, initial) : templateCreateBody(values);
    if (editing && Object.keys(body).length === 0) return form.reset(values);
    const result = await save.run([locale, body], editing ? t("saved") : tt("created"));
    if (!result.ok) {
      for (const [name, problem] of Object.entries(result.fields ?? {})) {
        const field = name.replace(".", "_");
        if (field in values) form.setError(field as Path<TemplateFormValues>, { message: problem });
      }
      return;
    }
    if (editing) form.reset(values);
    else router.push(`/app/email/templates/${result.data.id}`);
  });

  const editor = (
    <form onSubmit={submit} noValidate className="flex flex-col gap-6">
      <Field label={t("name")} hint={tt("nameHint")} error={msg(errors.name?.message)}>
        {(ids) => <Input maxLength={NAME_MAX} autoComplete="off" {...ids} {...form.register("name")} />}
      </Field>

      {langs.map((l) => (
        <fieldset key={l} className="flex flex-col gap-4">
          <legend className="mb-1 text-[14.5px] font-semibold">{t(`version.${l}`)}</legend>
          <p className="-mt-2 text-[14px] text-muted">{tt("versionHint")}</p>
          <Field label={t("subject")} error={msg(errors[`${l}_subject`]?.message)}>
            {(ids) => <Input maxLength={SUBJECT_MAX} autoComplete="off" lang={l} {...ids} {...form.register(`${l}_subject`)} />}
          </Field>
          <Field label={t("body")} hint={t("bodyHint")} error={msg(errors[`${l}_body`]?.message)}>
            {(ids) => <Textarea rows={10} maxLength={BODY_MAX} lang={l} {...ids} {...form.register(`${l}_body`)} />}
          </Field>
        </fieldset>
      ))}

      <div className="flex justify-end gap-2">
        {!editing && <Button onClick={() => router.push("/app/email/templates")}>{t("cancel")}</Button>}
        <Button type="submit" variant="primary" pending={save.pending} disabled={editing && !dirty}>
          {editing ? t("save") : tt("create")}
        </Button>
      </div>
    </form>
  );

  if (!editing) return <Card>{editor}</Card>;

  return (
    <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
      <Card title={tt("editTitle")}>{editor}</Card>
      <div className="flex flex-col gap-5">
        <Card title={tt("useCardTitle")} hint={tt("useCardHint")}>
          <div className="flex flex-col gap-1.5">
            {dirty ? (
              <p className="rounded-xl bg-panel px-3.5 py-3 text-[14.5px] leading-[1.55] text-ink/80">{tt("saveFirst")}</p>
            ) : (
              <UseTemplateButton templateId={templateId} name={initial.name} start={actions.start} />
            )}
          </div>
        </Card>
        <div className="flex justify-end">
          <ConfirmButton
            variant="danger-ghost"
            danger
            title={tt("deleteTitle", { name: initial.name })}
            description={tt("deleteBody")}
            confirmLabel={tt("delete")}
            onConfirm={async () => {
              const result = await remove.run([locale, templateId]);
              if (!result.ok) return false;
              toast.success(tt("deleted"));
              router.push("/app/email/templates");
              return true;
            }}
          >
            {tt("delete")}
          </ConfirmButton>
        </div>
      </div>
    </div>
  );
}
