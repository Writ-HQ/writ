"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { Controller, useForm, useWatch } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { eventKey, eventTypesFor, looksLikeEndpoint, MAX_DESCRIPTION, MAX_URL } from "@/lib/workspace/webhooks";

export type WebhookValues = { url: string; description: string; events: string[]; includePersonalData: boolean };
type Create = (locale: string, values: WebhookValues) => Promise<ActionResult<{ id: string; secret: string }>>;
type Update = (locale: string, id: string, values: WebhookValues) => Promise<ActionResult>;

const schema = z.object({
  url: z.string().trim().max(MAX_URL).refine(looksLikeEndpoint),
  description: z.string().trim().max(MAX_DESCRIPTION),
  events: z.array(z.string()).min(1),
  includePersonalData: z.boolean(),
});

/** Adds an endpoint, then shows its secret once and opens it. */
export function CreateWebhookButton({ create, packs }: { create: Create; packs: readonly string[] }) {
  const t = useTranslations("App.webhooks");
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [made, setMade] = useState<{ id: string; secret: string } | null>(null);
  const close = (o: boolean) => {
    setOpen(o);
    if (!o && made) router.push(`/app/settings/webhooks/${made.id}`);
    if (!o) setMade(null);
  };
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {t("create")}
      </Button>
      <Dialog open={open} onOpenChange={close} title={made ? t("secretTitle") : t("createTitle")} description={made ? t("secretBody") : t("createBody")}>
        {made ? (
          <Secret secret={made.secret} onDone={() => close(false)} />
        ) : (
          <WebhookForm
            submitLabel={t("createSubmit")}
            packs={packs}
            initial={{ url: "", description: "", events: [], includePersonalData: false }}
            save={async (locale, values) => {
              const result = await create(locale, values);
              if (result.ok) setMade(result.data);
              return result;
            }}
          />
        )}
      </Dialog>
    </>
  );
}

/** Changes an endpoint's address, description, events and personal data. */
export function EditWebhook({ id, initial, update, packs }: { id: string; initial: WebhookValues; update: Update; packs: readonly string[] }) {
  const t = useTranslations("App.webhooks");
  return <WebhookForm submitLabel={t("save")} initial={initial} packs={packs} save={(locale, values) => update(locale, id, values)} saved={t("saved")} />;
}

function WebhookForm({
  initial,
  save,
  submitLabel,
  saved,
  packs,
}: {
  initial: WebhookValues;
  /** The workspace's packs, which decide the events it can choose. */
  packs: readonly string[];
  save: (locale: string, values: WebhookValues) => Promise<ActionResult<unknown>>;
  submitLabel: string;
  saved?: string;
}) {
  const t = useTranslations("App.webhooks");
  const locale = useLocale();
  const { run, pending } = useAction(save);
  const form = useForm<WebhookValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const personal = useWatch({ control: form.control, name: "includePersonalData" });
  const submit = form.handleSubmit(async (values) => {
    const result = await run([locale, values], saved, { too_many_webhooks: t("tooMany"), provider_not_configured: t("notConfigured") });
    if (!result.ok && result.fields) {
      if (result.fields.url) form.setError("url", { message: t("urlInvalid") });
      if (result.fields.description) form.setError("description", { message: t("descriptionInvalid") });
    }
  });
  const errors = form.formState.errors;
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label={t("url")} hint={t("urlHint")} error={errors.url ? t("urlInvalid") : undefined}>
        {(ids) => <Input type="url" inputMode="url" autoComplete="off" placeholder="https://" maxLength={MAX_URL} {...ids} {...form.register("url")} />}
      </Field>
      <Field label={t("description")} hint={t("descriptionHint")} error={errors.description ? t("descriptionInvalid") : undefined}>
        {(ids) => <Input autoComplete="off" maxLength={MAX_DESCRIPTION} {...ids} {...form.register("description")} />}
      </Field>
      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 text-[13px] font-medium text-ink/80">{t("events")}</legend>
        <Controller
          control={form.control}
          name="events"
          render={({ field }) => (
            <div className="grid gap-1.5 sm:grid-cols-2">
              {eventTypesFor(packs).map((type) => (
                <label key={type} className="flex cursor-pointer items-start gap-2 text-[13.5px]">
                  <input
                    type="checkbox"
                    className="mt-0.5 size-4 shrink-0 accent-ink"
                    checked={field.value.includes(type)}
                    onChange={(e) => field.onChange(e.target.checked ? [...field.value, type] : field.value.filter((v) => v !== type))}
                  />
                  <span>{t(`eventNames.${eventKey(type)}` as Parameters<typeof t>[0])}</span>
                </label>
              ))}
            </div>
          )}
        />
        {errors.events && <p className="text-[12.5px] text-bad">{t("eventsRequired")}</p>}
      </fieldset>
      <label className="flex cursor-pointer items-start gap-2.5 text-[13.5px]">
        <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-ink" {...form.register("includePersonalData")} />
        <span>
          {t("personalData")}
          <span className={personal ? "block text-[12.5px] text-bad" : "block text-[12.5px] text-muted"}>{t("personalDataHint")}</span>
        </span>
      </label>
      <div className="mt-2 flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
}

function Secret({ secret, onDone }: { secret: string; onDone: () => void }) {
  const t = useTranslations("App.webhooks");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(secret);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Input readOnly value={secret} aria-label={t("secretLabel")} onFocus={(e) => e.currentTarget.select()} className="font-mono text-[12.5px]" />
      <p className="text-[12.5px] text-muted">{t("secretOnce")}</p>
      <div className="flex justify-end gap-2">
        <Button onClick={copy}>{copied ? t("copied") : t("copy")}</Button>
        <Button variant="primary" onClick={onDone}>
          {t("done")}
        </Button>
      </div>
    </div>
  );
}

/** Pausing, a test event, a new secret and removing, for one endpoint. */
export function WebhookActions({
  id,
  name,
  paused,
  actions,
}: {
  id: string;
  name: string;
  paused: boolean;
  actions: {
    pause: (locale: string, id: string, paused: boolean) => Promise<ActionResult>;
    test: (locale: string, id: string) => Promise<ActionResult>;
    rotate: (locale: string, id: string) => Promise<ActionResult<{ secret: string }>>;
    remove: (locale: string, id: string) => Promise<ActionResult>;
  };
}) {
  const t = useTranslations("App.webhooks");
  const locale = useLocale();
  const pause = useAction(actions.pause);
  const test = useAction(actions.test);
  const rotate = useAction(actions.rotate);
  const remove = useAction(actions.remove);
  const [secret, setSecret] = useState<string | null>(null);
  return (
    <div className="flex flex-wrap gap-2">
      <Button pending={pause.pending} onClick={() => pause.run([locale, id, !paused], paused ? t("resumed") : t("paused"))}>
        {paused ? t("resume") : t("pause")}
      </Button>
      <Button pending={test.pending} onClick={() => test.run([locale, id], t("testQueued"))}>
        {t("test")}
      </Button>
      <ConfirmButton
        size="md"
        title={t("rotateTitle")}
        description={t("rotateBody")}
        confirmLabel={t("rotate")}
        onConfirm={async () => {
          const result = await rotate.run([locale, id]);
          if (result.ok) setSecret(result.data.secret);
          return result.ok;
        }}
      >
        {t("rotate")}
      </ConfirmButton>
      <ConfirmButton
        size="md"
        danger
        variant="danger-ghost"
        title={t("deleteTitle", { name })}
        description={t("deleteBody")}
        confirmLabel={t("delete")}
        onConfirm={async () => (await remove.run([locale, id])).ok}
      >
        {t("delete")}
      </ConfirmButton>
      <Dialog open={secret !== null} onOpenChange={(o) => !o && setSecret(null)} title={t("secretTitle")} description={t("secretBody")}>
        {secret && <Secret secret={secret} onDone={() => setSecret(null)} />}
      </Dialog>
    </div>
  );
}
