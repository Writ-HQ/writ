"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { controlStyle, Field, Input, Select } from "@/components/app/field";
import { PasswordInput } from "@/components/auth/password-input";
import { Card } from "@/components/dashboard/kit";
import type { ActionError, ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { components } from "@/lib/api/schema.gen";
import { knownProvider, looksLikeAddress, looksLikeHost, type MailboxValues } from "@/lib/workspace/mailbox";

type Mailbox = components["schemas"]["OwnMailbox"];
type Connect = (locale: string, values: MailboxValues) => Promise<ActionResult>;
type Disconnect = (locale: string) => Promise<ActionResult>;

const schema = z.object({
  address: z.string().trim().max(254).refine(looksLikeAddress),
  displayName: z.string().trim().max(100),
  host: z.string().trim().refine(looksLikeHost),
  port: z.union([z.literal(465), z.literal(587)]),
  username: z.string().trim().min(1).max(254),
  password: z.string().min(1).max(1000),
});

// The API's field names, as the form's.
const formField: Record<string, keyof MailboxValues> = {
  address: "address",
  display_name: "displayName",
  host: "host",
  port: "port",
  username: "username",
  password: "password",
};

/**
 * One's own mailbox in this workspace (decision 0086): what is connected
 * and whether it works, or the form to connect one. The password is never
 * shown again once saved.
 */
export function OwnMailbox({
  mailbox,
  displayName,
  connect,
  disconnect,
}: {
  mailbox: Mailbox | null;
  /** The person's own name, to suggest as the name to show. */
  displayName: string;
  connect: Connect;
  disconnect: Disconnect;
}) {
  const t = useTranslations("App.ownMailbox");
  const locale = useLocale();
  const [replacing, setReplacing] = useState(false);
  const remove = useAction(disconnect);

  if (mailbox && !replacing) {
    const broken = mailbox.status === "needs_reconnect";
    return (
      <div className="space-y-4">
        {broken && (
          <div role="alert" className="rounded-[16px] bg-bad/8 p-4 text-[15px] ring-1 ring-bad/30">
            <p className="font-medium text-bad">{t("brokenTitle")}</p>
            <p className="mt-1 text-ink/80">{t("brokenBody")}</p>
          </div>
        )}
        <Card title={t("connectedTitle")} hint={broken ? t("statusBroken") : t("statusWorking")}>
          <dl className="grid gap-x-6 gap-y-2 text-[15px] sm:grid-cols-[max-content_1fr]">
            <dt className="text-muted">{t("address")}</dt>
            <dd className="break-all">{mailbox.address}</dd>
            <dt className="text-muted">{t("displayName")}</dt>
            <dd>{mailbox.display_name || t("noName")}</dd>
            <dt className="text-muted">{t("server")}</dt>
            <dd className="break-all">{t("serverValue", { host: mailbox.host, port: mailbox.port })}</dd>
            <dt className="text-muted">{t("username")}</dt>
            <dd className="break-all">{mailbox.username}</dd>
          </dl>
          <div className="mt-5 flex flex-wrap gap-2">
            <Button variant={broken ? "primary" : "secondary"} onClick={() => setReplacing(true)}>
              {broken ? t("reconnect") : t("replace")}
            </Button>
            <ConfirmButton
              size="md"
              danger
              variant="danger-ghost"
              title={t("disconnectTitle")}
              description={t("disconnectBody")}
              confirmLabel={t("disconnect")}
              onConfirm={async () => (await remove.run([locale], t("disconnected"))).ok}
            >
              {t("disconnect")}
            </ConfirmButton>
          </div>
        </Card>
      </div>
    );
  }

  return (
    <Card title={mailbox ? t("replaceTitle") : t("connectTitle")} hint={t("connectHint")}>
      <MailboxForm
        connect={connect}
        initial={{
          address: mailbox?.address ?? "",
          displayName: mailbox?.display_name ?? displayName,
          host: mailbox?.host ?? "",
          port: mailbox?.port ?? 587,
          username: mailbox?.username ?? "",
          password: "",
        }}
        onCancel={mailbox ? () => setReplacing(false) : undefined}
        onSaved={() => setReplacing(false)}
      />
    </Card>
  );
}

function MailboxForm({
  connect,
  initial,
  onCancel,
  onSaved,
}: {
  connect: Connect;
  initial: MailboxValues;
  onCancel?: () => void;
  onSaved: () => void;
}) {
  const t = useTranslations("App.ownMailbox");
  const locale = useLocale();
  const { run, pending } = useAction(connect);
  const form = useForm<MailboxValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const [failed, setFailed] = useState<ActionError | null>(null);
  const [provider, setProvider] = useState(() => knownProvider(initial.address));

  // The user name follows the address until the person types one of
  // their own, and a known provider's server is filled in unless the
  // person chose another.
  const [usernameFollows, setUsernameFollows] = useState(!initial.username || initial.username === initial.address);
  const onAddress = (address: string) => {
    const known = knownProvider(address);
    const { host } = form.getValues();
    if (known && (!host || host === provider?.host)) {
      form.setValue("host", known.host);
      form.setValue("port", known.port);
    }
    setProvider(known);
    if (usernameFollows) form.setValue("username", address.trim());
  };

  const submit = form.handleSubmit(async (values) => {
    setFailed(null);
    const testWords: Partial<Record<ActionError, string>> = {
      connection_failed: t("failures.connection_failed"),
      tls_required: t("failures.tls_required"),
      sign_in_refused: t("failures.sign_in_refused"),
      sender_refused: t("failures.sender_refused"),
      timeout: t("failures.timeout"),
      address_not_allowed: t("failures.address_not_allowed"),
      provider_not_configured: t("notConfiguredBody"),
    };
    const result = await run([locale, values], t("connected"), testWords);
    if (result.ok) {
      form.reset({ ...values, password: "" });
      onSaved();
      return;
    }
    if (result.error in testWords) setFailed(result.error);
    for (const field of Object.keys(result.fields ?? {})) {
      const name = formField[field];
      if (name) form.setError(name, { message: t(`invalid.${name}`) });
    }
  });

  const errors = form.formState.errors;
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      {failed && failed !== "provider_not_configured" && (
        <div role="alert" className="rounded-[14px] bg-bad/8 p-3.5 text-[14.5px] ring-1 ring-bad/30">
          <p className="font-medium text-bad">{t("testFailed")}</p>
          <p className="mt-1 text-ink/80">{t(`failures.${failed}` as Parameters<typeof t>[0])}</p>
        </div>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("address")} hint={t("addressHint")} error={errors.address ? t("invalid.address") : undefined}>
          {(ids) => (
            <Input
              type="email"
              autoComplete="email"
              maxLength={254}
              {...ids}
              {...form.register("address", { onChange: (e: React.ChangeEvent<HTMLInputElement>) => onAddress(e.target.value) })}
            />
          )}
        </Field>
        <Field label={t("displayName")} hint={t("displayNameHint")} error={errors.displayName ? t("invalid.displayName") : undefined}>
          {(ids) => <Input autoComplete="name" maxLength={100} {...ids} {...form.register("displayName")} />}
        </Field>
        <Field label={t("host")} hint={t("hostHint")} error={errors.host ? t("invalid.host") : undefined}>
          {(ids) => <Input autoComplete="off" spellCheck={false} placeholder="smtp.example.com" maxLength={253} {...ids} {...form.register("host")} />}
        </Field>
        <Field label={t("port")} hint={t("portHint")}>
          {(ids) => (
            <Select {...ids} {...form.register("port", { setValueAs: (v) => Number(v) })}>
              <option value={587}>{t("port587")}</option>
              <option value={465}>{t("port465")}</option>
            </Select>
          )}
        </Field>
        <Field label={t("username")} hint={t("usernameHint")} error={errors.username ? t("invalid.username") : undefined}>
          {(ids) => <Input autoComplete="username" spellCheck={false} maxLength={254} {...ids} {...form.register("username", { onChange: () => setUsernameFollows(false) })} />}
        </Field>
        <Field
          label={t("password")}
          hint={provider?.appPassword ? t(`appPassword.${provider.provider}` as Parameters<typeof t>[0]) : t("passwordHint")}
          error={errors.password ? t("invalid.password") : undefined}
        >
          {(ids) => (
            <Controller
              control={form.control}
              name="password"
              render={({ field }) => (
                <PasswordInput
                  autoComplete="new-password"
                  maxLength={1000}
                  className={controlStyle}
                  {...ids}
                  name={field.name}
                  value={field.value}
                  onChange={field.onChange}
                  onBlur={field.onBlur}
                />
              )}
            />
          )}
        </Field>
      </div>
      {provider?.provider === "microsoft" && <p className="text-[14px] text-muted">{t("microsoftNote")}</p>}
      <div className="mt-1 flex flex-wrap justify-end gap-2">
        {onCancel && (
          <Button type="button" onClick={onCancel}>
            {t("cancel")}
          </Button>
        )}
        <Button type="submit" variant="primary" pending={pending}>
          {pending ? t("testing") : t("testAndSave")}
        </Button>
      </div>
    </form>
  );
}
