"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useState, type FormEvent } from "react";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { controlStyle, Field, Input } from "@/components/app/field";
import { PasswordInput } from "@/components/auth/password-input";
import { PROVIDER_NAMES } from "@/components/auth/provider-buttons";
import type { components } from "@/lib/api/schema.gen";
import type { MethodsView, Wanted } from "@/lib/auth/methods-flow";
import { assertionJSON, attestationJSON, creationOptions, keyDay, offersAdd, requestOptions, type SetupMethod } from "@/lib/auth/sign-in-steps";

import { SettingsCard } from "./settings-card";

type Methods = components["schemas"]["SignInMethods"];
type Key = components["schemas"]["SignInMethodKey"];
type Change = (prev: MethodsView, form: FormData) => Promise<MethodsView>;

const SECTIONS = [
  { method: "passkey", text: "passkeys" },
  { method: "authenticator_app", text: "app" },
  { method: "security_key", text: "securityKeys" },
] as const satisfies readonly { method: SetupMethod; text: string }[];

/** The person's own sign-in methods, each added or removed after they confirm who they are. */
export function SignInMethods({ methods, change }: { methods: Methods; change: Change }) {
  const t = useTranslations("App.signInMethods");
  const te = useTranslations("Auth.signIn.errors");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(change, { step: "idle" } satisfies MethodsView as MethodsView);
  // Closing the dialog leaves the view where it was; the next answer opens it again.
  const [closed, setClosed] = useState<MethodsView | null>(null);

  const send = (fields: Record<string, string>) => {
    const form = new FormData();
    for (const [k, v] of Object.entries({ ...fields, locale })) form.set(k, v);
    startTransition(() => dispatch(form));
  };
  const want = (wanted: Wanted) => send({ intent: "want", ...wanted });

  useEffect(() => {
    if (view.done) toast.success(view.done === "added" ? t("added") : t("removed"));
  }, [view, t]);

  const words = (error: NonNullable<MethodsView["error"]>) => {
    if (error === "last" || error === "confirm_failed" || error === "expired" || error === "invalid") return t(`errors.${error}`);
    // Only changes to accounts in the admin panel are refused so.
    if (error === "last_owner" || error === "account_closed" || error === "conflict") return t("errors.invalid");
    return te(error);
  };
  const keys: Record<SetupMethod, Key[]> = {
    passkey: methods.passkeys,
    security_key: methods.security_keys,
    authenticator_app: methods.authenticator_app ? [{ id: "", name: t("app.one") }] : [],
  };

  return (
    <div className="flex flex-col gap-4">
      {view.step === "idle" && view.error && (
        <p role="alert" data-methods-error className="rounded-xl bg-white px-4 py-3 text-[15px] ring-1 ring-line">
          {words(view.error)}
        </p>
      )}
      {SECTIONS.map(({ method, text }) => (
        <section key={method} aria-labelledby={`${method}-heading`} data-method={method}>
          <SettingsCard
            headingId={`${method}-heading`}
            title={t(`${text}.title`)}
            body={t(`${text}.body`)}
            action={
              offersAdd(method, methods.can_add, keys[method].length) && (
                <Button disabled={pending} onClick={() => want({ action: "add", method })}>
                  {t(`${text}.add`)}
                </Button>
              )
            }
          >
            {keys[method].length === 0 ? (
              <p className="text-[15px] text-muted">{t(`${text}.none`)}</p>
            ) : (
              <ul className="divide-y divide-line">
                {keys[method].map((key) => (
                  <MethodRow key={key.id} method={method} item={key} pending={pending} onRemove={() => want({ action: "remove", method, ...(key.id ? { id: key.id } : {}) })} />
                ))}
              </ul>
            )}
          </SettingsCard>
        </section>
      ))}
      {methods.providers.length > 0 && (
        <section aria-labelledby="provider-heading" data-method="provider">
          <SettingsCard headingId="provider-heading" title={t("providers.title")} body={t("providers.body")}>
            <ul className="divide-y divide-line">
              {methods.providers.map(({ id, provider, name }) => (
                <MethodRow
                  key={id}
                  method="provider"
                  item={{ id, name: provider ? t("providers.one", { provider: PROVIDER_NAMES[provider], name }) : name }}
                  pending={pending}
                  onRemove={() => want({ action: "remove", method: "provider", id })}
                />
              ))}
            </ul>
          </SettingsCard>
        </section>
      )}
      <Dialog
        open={view.step !== "idle" && closed !== view}
        onOpenChange={(open) => !open && setClosed(view)}
        title={view.step === "setup" && view.setup ? t(`setup.${view.setup.method}`) : t("confirm.title")}
        description={view.step === "setup" ? undefined : t("confirm.body")}
      >
        <ConfirmStep key={view.step} view={view} pending={pending} send={send} error={view.error ? words(view.error) : undefined} />
      </Dialog>
    </div>
  );
}

function MethodRow({ method, item, pending, onRemove }: { method: SetupMethod | "provider"; item: Key; pending: boolean; onRemove: () => void }) {
  const t = useTranslations("App.signInMethods");
  const format = useFormatter();
  const day = keyDay(item.name);
  const name = day ? t("addedOn", { date: format.dateTime(day, { dateStyle: "long", timeZone: "UTC" }) }) : item.name;
  return (
    <li className="flex items-center justify-between gap-3 py-2.5 first:pt-0 last:pb-0">
      <span className="min-w-0 truncate text-[15px] font-medium">{name}</span>
      <ConfirmButton
        title={t(`remove.${method}`)}
        description={t("remove.body")}
        confirmLabel={t("remove.confirm")}
        danger
        variant="danger-ghost"
        disabled={pending}
        onConfirm={async () => {
          onRemove();
          return true;
        }}
      >
        {t("remove.button")}
      </ConfirmButton>
    </li>
  );
}

/** What the dialog asks for: who the person is, the new method, or the code sent to a new address. */
export function ConfirmStep({ view, pending, send, error }: { view: MethodsView; pending: boolean; send: (fields: Record<string, string>) => void; error?: string }) {
  const t = useTranslations("App.signInMethods");
  const tp = useTranslations("App.profile");
  const ts = useTranslations("Auth.signIn");
  const [usePassword, setUsePassword] = useState(false);
  const [keyProblem, setKeyProblem] = useState<"key_cancelled" | "key_unsupported" | undefined>();
  const step = view.step === "passkey" && usePassword ? "password" : view.step;
  const problem = keyProblem ? ts(`errors.${keyProblem}`) : error;

  const submit = (intent: string, field: string) => (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const value = new FormData(e.currentTarget).get(field);
    setKeyProblem(undefined);
    send({ intent, [field]: typeof value === "string" ? value : "" });
  };
  // Passkeys and keys are asked for on a click, as some browsers require.
  const withKey = async (ask: () => Promise<Record<string, unknown>>, intent: string) => {
    if (!window.PublicKeyCredential || !navigator.credentials) return setKeyProblem("key_unsupported");
    setKeyProblem(undefined);
    let credential: Record<string, unknown>;
    try {
      credential = await ask();
    } catch {
      return setKeyProblem("key_cancelled");
    }
    send({ intent, credential: JSON.stringify(credential) });
  };
  const askForKey = () =>
    withKey(async () => {
      const got = await navigator.credentials.get(requestOptions(view.webauthn ?? {}));
      return assertionJSON(got as unknown as Parameters<typeof assertionJSON>[0]);
    }, "passkey");
  const createKey = () =>
    withKey(async () => {
      const got = await navigator.credentials.create(creationOptions(view.setup?.creation ?? {}));
      return attestationJSON(got as unknown as Parameters<typeof attestationJSON>[0]);
    }, "setup_finish");

  const codeInput = (
    <Field label={ts("codeLabel")}>
      {(ids) => <Input {...ids} name="code" required inputMode="numeric" pattern="[0-9 ]{6,7}" maxLength={7} autoComplete="one-time-code" />}
    </Field>
  );
  const button = (label: string, onClick?: () => void) => (
    <Button variant="primary" type={onClick ? "button" : "submit"} pending={pending} onClick={onClick}>
      {label}
    </Button>
  );

  return (
    <div className="flex flex-col gap-4">
      {problem && (
        <p role="alert" data-methods-error className="rounded-lg bg-panel px-3 py-2.5 text-[15px]">
          {problem}
        </p>
      )}
      {step === "password" && (
        <form onSubmit={submit("password", "password")} className="flex flex-col items-start gap-4">
          <Field label={ts("passwordLabel")}>
            {(ids) => <PasswordInput {...ids} className={controlStyle} name="password" required maxLength={1000} autoComplete="current-password" />}
          </Field>
          {button(ts("continue"))}
        </form>
      )}
      {step === "code" && (
        <form onSubmit={submit("code", "code")} className="flex flex-col items-start gap-4">
          {codeInput}
          {button(ts("continue"))}
        </form>
      )}
      {step === "email_code" && (
        <form onSubmit={submit("email_code", "code")} className="flex flex-col items-start gap-4">
          <p className="text-[15px]" data-email-code>
            {tp("emailCodeSent", { email: view.wanted?.action === "email" ? view.wanted.email : "" })}
          </p>
          <Field label={tp("emailCodeLabel")}>
            {(ids) => <Input {...ids} name="code" required inputMode="numeric" pattern="[0-9 ]{6,7}" maxLength={7} autoComplete="one-time-code" />}
          </Field>
          {button(tp("emailFinish"))}
        </form>
      )}
      {(step === "passkey" || step === "security_key") && (
        <div className="flex flex-wrap gap-2">
          {button(step === "passkey" ? ts("passkeyButton") : ts("securityKeyButton"), () => void askForKey())}
          {step === "passkey" && view.passwordAllowed && <Button onClick={() => setUsePassword(true)}>{ts("usePassword")}</Button>}
        </div>
      )}
      {step === "setup" && view.setup?.method === "authenticator_app" && (
        <form onSubmit={submit("setup_finish", "code")} className="flex flex-col items-start gap-4">
          <p className="text-[15px]">{ts("setupAppScan")}</p>
          {/* A data URL drawn on the server: nothing for next/image to optimise. */}
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src={view.setup.qr} alt={ts("setupAppQrAlt")} width={176} height={176} className="mx-auto bg-white" />
          <div>
            <p className="text-[14px] text-muted">{ts("setupAppSecret")}</p>
            <p className="mt-1 font-mono text-[14px] break-all select-all" data-totp-secret>
              {view.setup.secret}
            </p>
          </div>
          {codeInput}
          {button(t("setup.finish"))}
        </form>
      )}
      {step === "setup" && view.setup?.creation && (
        <div className="flex flex-col items-start gap-4">
          <p className="text-[15px]">{view.setup.method === "passkey" ? t("setup.passkeyPrompt") : t("setup.securityKeyPrompt")}</p>
          {button(view.setup.method === "passkey" ? ts("setupPasskeyButton") : ts("setupSecurityKeyButton"), () => void createKey())}
        </div>
      )}
    </div>
  );
}
