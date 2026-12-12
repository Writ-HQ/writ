"use client";

import { useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState, useState } from "react";

import { signUpStep } from "@/app/[locale]/login/actions";
import { inputStyle } from "@/components/auth/fields";
import { NewPasswordFields } from "@/components/auth/new-password-fields";
import { OwnSignInForm } from "@/components/auth/own-sign-in-form";
import { ProviderButtons } from "@/components/auth/provider-buttons";
import { primaryButton } from "@/components/auth/styles";
import { TermsDialog } from "@/components/auth/terms-dialog";
import { TERMS_VERSION } from "@/components/auth/terms-docs";
import { Link } from "@/i18n/navigation";
import { useInvitation } from "@/components/auth/use-invitation";
import type { SignInProvider } from "@/lib/auth/sign-in-steps";
import type { SignUpView } from "@/lib/auth/sign-up-flow";

const labelStyle = "mb-1.5 block text-sm font-medium";
const linkButton = "text-sm font-medium text-ink underline-offset-4 hover:underline disabled:opacity-60";
const linkStyle = "font-medium text-ink underline underline-offset-4";

// Creating an account (decision 0069, phase 4): name and email, the
// emailed code, a password, then the sign-in goes on with a second step.
// The page says the same whether or not the address has an account. What
// was typed is kept only in this component. While sign-up is closed, only
// someone who opened an invitation in this tab gets the form; the API
// checks that it is theirs.
export function SignUpForm({ authRequest, providers, closed }: { authRequest: string; providers: SignInProvider[]; closed: boolean }) {
  const t = useTranslations("Auth.signUp");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(signUpStep, { step: "details" } satisfies SignUpView as SignUpView);
  const [person, setPerson] = useState({ givenName: "", familyName: "", email: "" });
  const [sentAgain, setSentAgain] = useState(false);
  // The terms are agreed to once, before the first code is sent.
  const [agreed, setAgreed] = useState(false);
  const [asking, setAsking] = useState(false);
  const invitation = useInvitation();

  function send(fields: Record<string, string>) {
    const form = new FormData();
    for (const [k, v] of Object.entries(fields)) form.set(k, v);
    startTransition(() => dispatch(form));
  }
  // Called only once the terms were agreed to in the window.
  const start = () => send({ intent: "start", authRequest, locale, terms: TERMS_VERSION, ...person, ...(invitation ? { invitation } : {}) });
  const value = (e: React.FormEvent<HTMLFormElement>, name: string) => {
    const v = new FormData(e.currentTarget).get(name);
    return typeof v === "string" ? v : "";
  };

  if (view.step === "signed_up" && view.next) {
    return <OwnSignInForm authRequest={authRequest} initial={view.next} initialEmail={person.email} />;
  }

  if (closed && !invitation) {
    if (invitation === undefined) return null;
    return (
      <p role="status" data-sign-up-closed className="text-[15px]">
        {t("errors.closed")}
      </p>
    );
  }

  return (
    <div>
      {view.error && (
        <p role="alert" data-sign-up-error className="mb-5 rounded-[10px] border border-line bg-panel px-3.5 py-3 text-sm">
          {t(view.error === "closed" && invitation ? "errors.notInvited" : `errors.${view.error}`)}{" "}
          {view.error === "expired" && (
            <Link href="/signup" className={linkStyle}>
              {t("startAgain")}
            </Link>
          )}
        </p>
      )}

      {view.step === "details" && <ProviderButtons authRequest={authRequest} providers={providers} />}
      {view.step === "details" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            setSentAgain(false);
            if (agreed) start();
            else setAsking(true);
          }}
        >
          {(
            [
              ["givenName", "given-name", "text", 100],
              ["familyName", "family-name", "text", 100],
              ["email", "email", "email", 200],
            ] as const
          ).map(([name, autoComplete, type, maxLength], i) => (
            <div key={name} className={i > 0 ? "mt-5" : undefined}>
              <label htmlFor={name} className={labelStyle}>
                {t(name)}
              </label>
              <input
                id={name}
                name={name}
                type={type}
                required
                maxLength={maxLength}
                autoComplete={autoComplete}
                autoFocus={i === 0}
                value={person[name]}
                onChange={(e) => setPerson((p) => ({ ...p, [name]: e.target.value }))}
                className={inputStyle}
              />
            </div>
          ))}
          <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : t("sendCode")}
          </button>
          <TermsDialog
            open={asking}
            onOpenChange={setAsking}
            onAgree={() => {
              setAgreed(true);
              start();
            }}
          />
        </form>
      )}

      {view.step === "code" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            setSentAgain(false);
            send({ intent: "code", code: value(e, "code") });
          }}
        >
          <p role="status" className="mb-5 text-[15px]" data-code-sent>
            {t(sentAgain && !pending && !view.error ? "sentAgain" : "sent", { email: person.email })}
          </p>
          <label htmlFor="code" className={labelStyle}>
            {t("codeLabel")}
          </label>
          <input
            id="code"
            name="code"
            required
            inputMode="numeric"
            pattern="[0-9 ]{6,7}"
            maxLength={7}
            autoComplete="one-time-code"
            autoFocus
            className={inputStyle}
          />
          <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : t("checkCode")}
          </button>
          <p className="mt-4 text-sm text-muted">{t("codeHelp")}</p>
          <p className="mt-3 flex flex-wrap gap-x-5 gap-y-2">
            <button
              type="button"
              disabled={pending}
              onClick={() => {
                setSentAgain(true);
                start();
              }}
              className={linkButton}
            >
              {t("sendAgain")}
            </button>
            <button type="button" disabled={pending} onClick={() => send({ intent: "restart" })} className={linkButton}>
              {t("changeEmail")}
            </button>
          </p>
        </form>
      )}

      {view.step === "password" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            send({ intent: "password", password: value(e, "password"), again: value(e, "again") });
          }}
        >
          <p className="mb-5 text-[15px]">{t("passwordIntro")}</p>
          {/* For password managers: the account this password is for. */}
          <input type="email" name="username" autoComplete="username" value={person.email} readOnly hidden />
          <NewPasswordFields rules={view.rules} label={t("passwordLabel")} again={t("againLabel")} />
          <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : t("create")}
          </button>
        </form>
      )}
    </div>
  );
}
