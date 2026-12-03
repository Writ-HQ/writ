"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useForm, type Path } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { settingsBody, settingsToForm, type MailSettings, type MailSettingsFormValues } from "@/lib/email/email";

import { useMailAction } from "./use-mail-action";

const schema = z
  .object({
    from_name: z.string().trim().min(1, "required").max(100, "tooLong"),
    reply_to: z.string().trim().min(1, "required").max(254, "tooLong").pipe(z.email("email")),
    postal_address: z.string().trim().min(1, "required").max(300, "tooLong"),
  })
  .strict();

/**
 * Who the workspace's email is from: the name, where replies go, and the
 * postal address every message carries. Owners and admins edit them;
 * staff see them, and who to ask.
 */
export function MailSettingsPanel({
  settings,
  canManage,
  save,
}: {
  /** Null when they could not be loaded. */
  settings: MailSettings | null;
  canManage: boolean;
  save: (locale: string, body: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.email.settings");
  if (!settings) return <p className="text-[13.5px] text-muted">{t("loadError")}</p>;
  if (!canManage) {
    return settings.configured ? (
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 text-[13.5px]">
        <dt className="text-muted">{t("fromName")}</dt>
        <dd>{settings.from_name}</dd>
        <dt className="text-muted">{t("replyTo")}</dt>
        <dd className="break-all">{settings.reply_to}</dd>
        <dt className="text-muted">{t("postalAddress")}</dt>
        <dd className="whitespace-pre-line">{settings.postal_address}</dd>
      </dl>
    ) : (
      <p className="text-[13.5px] text-muted">{t("askManager")}</p>
    );
  }
  return <SettingsForm initial={settingsToForm(settings)} save={save} />;
}

function SettingsForm({ initial, save }: { initial: MailSettingsFormValues; save: (locale: string, body: unknown) => Promise<ActionResult> }) {
  const t = useTranslations("App.email.settings");
  const locale = useLocale();
  const run = useMailAction(save, "settings");
  const form = useForm<MailSettingsFormValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const errors = form.formState.errors;
  const msg = (m: string | undefined) => (m ? t(m === "required" || m === "tooLong" || m === "email" ? `errors.${m}` : "errors.invalid") : undefined);

  const submit = form.handleSubmit(async (values) => {
    const body = settingsBody(values);
    const result = await run.run([locale, body], t("saved"));
    if (result.ok) form.reset(body);
    else
      for (const [name, problem] of Object.entries(result.fields ?? {})) {
        if (name in values) form.setError(name as Path<MailSettingsFormValues>, { message: problem });
      }
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("fromName")} hint={t("fromNameHint")} error={msg(errors.from_name?.message)}>
          {(ids) => <Input maxLength={100} autoComplete="organization" {...ids} {...form.register("from_name")} />}
        </Field>
        <Field label={t("replyTo")} hint={t("replyToHint")} error={msg(errors.reply_to?.message)}>
          {(ids) => <Input type="email" maxLength={254} autoComplete="email" {...ids} {...form.register("reply_to")} />}
        </Field>
      </div>
      <Field label={t("postalAddress")} hint={t("postalAddressHint")} error={msg(errors.postal_address?.message)}>
        {(ids) => <Textarea rows={3} maxLength={300} autoComplete="street-address" {...ids} {...form.register("postal_address")} />}
      </Field>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={run.pending} disabled={!form.formState.isDirty}>
          {t("save")}
        </Button>
      </div>
    </form>
  );
}
