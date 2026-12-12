"use client";

import { useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useState, type FormEvent } from "react";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { MethodsView } from "@/lib/auth/methods-flow";

import { ConfirmStep } from "./sign-in-methods";

type Profile = { givenName: string; familyName: string; email: string };
type Rename = (locale: string, values: { givenName: string; familyName: string }) => Promise<ActionResult<Profile>>;
type Change = (prev: MethodsView, form: FormData) => Promise<MethodsView>;

/** The person's name, changed at once. */
export function NameForm({ profile, rename }: { profile: Profile; rename: Rename }) {
  const t = useTranslations("App.profile");
  const locale = useLocale();
  const { run, pending } = useAction(rename);
  const [fields, setFields] = useState<Record<string, string>>({});

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    const result = await run([locale, { givenName: String(form.get("givenName") ?? ""), familyName: String(form.get("familyName") ?? "") }], t("nameSaved"));
    setFields(result.ok ? {} : (result.fields ?? {}));
  };

  return (
    <form onSubmit={submit} className="flex flex-col items-start gap-4" data-name-form>
      <div className="grid w-full gap-4 sm:grid-cols-2">
        <Field label={t("givenName")} error={fields.givenName ? t("nameInvalid") : undefined}>
          {(ids) => <Input {...ids} name="givenName" defaultValue={profile.givenName} required maxLength={100} autoComplete="given-name" />}
        </Field>
        <Field label={t("familyName")} error={fields.familyName ? t("nameInvalid") : undefined}>
          {(ids) => <Input {...ids} name="familyName" defaultValue={profile.familyName} required maxLength={100} autoComplete="family-name" />}
        </Field>
      </div>
      <Button type="submit" variant="primary" size="sm" pending={pending}>
        {t("saveName")}
      </Button>
    </form>
  );
}

/**
 * The person's address: a new one is asked for, then who they are
 * (passkey, or password and second step), then the code emailed to it.
 */
export function EmailChange({ email, change }: { email: string; change: Change }) {
  const t = useTranslations("App.profile");
  const tm = useTranslations("App.signInMethods");
  const te = useTranslations("Auth.signIn.errors");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(change, { step: "idle" } satisfies MethodsView as MethodsView);
  const [asking, setAsking] = useState(false);
  const [closed, setClosed] = useState<MethodsView | null>(null);

  const send = (fields: Record<string, string>) => {
    const form = new FormData();
    for (const [k, v] of Object.entries({ ...fields, locale })) form.set(k, v);
    startTransition(() => dispatch(form));
  };

  useEffect(() => {
    if (view.done === "email_changed") toast.success(t("emailChanged"));
  }, [view, t]);

  const words = (error: NonNullable<MethodsView["error"]>) => {
    if (error === "invalid") return t("emailInvalid");
    if (error === "confirm_failed" || error === "expired") return tm(`errors.${error}`);
    if (error === "last" || error === "last_owner" || error === "account_closed" || error === "conflict") return tm("errors.invalid");
    return te(error);
  };

  const submitAddress = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const value = new FormData(e.currentTarget).get("email");
    setAsking(false);
    send({ intent: "want", action: "email", email: typeof value === "string" ? value : "" });
  };

  return (
    <div className="flex flex-col items-start gap-4">
      <p className="text-[13.5px]">
        <span className="text-muted">{t("currentEmail")}</span> <span className="font-medium">{email || t("noEmail")}</span>
      </p>
      {view.step === "idle" && view.error && (
        <p role="alert" data-email-error className="rounded-lg bg-panel px-3 py-2.5 text-[13.5px]">
          {words(view.error)}
        </p>
      )}
      <Button size="sm" disabled={pending} onClick={() => setAsking(true)}>
        {t("changeEmail")}
      </Button>
      <Dialog open={asking} onOpenChange={setAsking} title={t("changeEmail")} description={t("changeEmailBody")}>
        <form onSubmit={submitAddress} className="flex flex-col items-start gap-4">
          <Field label={t("newEmail")}>{(ids) => <Input {...ids} name="email" type="email" required maxLength={200} autoComplete="email" />}</Field>
          <Button type="submit" variant="primary" pending={pending}>
            {t("sendCode")}
          </Button>
        </form>
      </Dialog>
      <Dialog
        open={view.step !== "idle" && closed !== view}
        onOpenChange={(open) => !open && setClosed(view)}
        title={view.step === "email_code" ? t("emailCodeTitle") : tm("confirm.title")}
        description={view.step === "email_code" ? undefined : tm("confirm.body")}
      >
        <ConfirmStep key={view.step} view={view} pending={pending} send={send} error={view.error ? words(view.error) : undefined} />
      </Dialog>
    </div>
  );
}

/** Leaves one workspace, after asking. */
export function LeaveWorkspace({ id, name, leave }: { id: string; name: string; leave: (locale: string, tenantId: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.profile");
  const locale = useLocale();
  const { run, pending } = useAction(leave);
  return (
    <ConfirmButton
      title={t("leaveTitle", { name })}
      description={t("leaveBody")}
      confirmLabel={t("leaveConfirm")}
      danger
      variant="danger-ghost"
      disabled={pending}
      onConfirm={async () => (await run([locale, id], t("left", { name }))).ok}
    >
      {t("leave")}
    </ConfirmButton>
  );
}
