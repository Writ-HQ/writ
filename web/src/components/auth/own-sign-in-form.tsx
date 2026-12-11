"use client";

import { useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useRef, useState } from "react";

import { signInStep } from "@/app/[locale]/login/actions";
import { inputStyle } from "@/components/auth/fields";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import { assertionJSON, requestOptions, type SignInView } from "@/lib/auth/sign-in-steps";

const labelStyle = "mb-1.5 block text-sm font-medium";
const linkButton = "text-sm font-medium text-ink underline-offset-4 hover:underline";

type Props = { authRequest: string };

// Writ's own sign-in (decision 0069): email, then a passkey or a password,
// then an authenticator app code or a security key, each checked by the
// API through a server action. The email is kept only in this component,
// to show whose sign-in it is.
export function OwnSignInForm({ authRequest }: Props) {
  const t = useTranslations("Auth.signIn");
  const [view, dispatch, pending] = useActionState(signInStep, { step: "email" } satisfies SignInView);
  const [email, setEmail] = useState("");
  // "Use my password instead" from the passkey step: the state allows it.
  const [usePassword, setUsePassword] = useState(false);
  const [keyProblem, setKeyProblem] = useState<"cancelled" | "unsupported" | undefined>();
  const step = usePassword && view.step === "passkey" ? "password" : view.step;
  const startedFor = useRef<object | null>(null);

  function send(fields: Record<string, string>) {
    const form = new FormData();
    for (const [k, v] of Object.entries(fields)) form.set(k, v);
    setKeyProblem(undefined);
    startTransition(() => dispatch(form));
  }

  async function askForKey(options: Record<string, unknown> | undefined) {
    if (!options) return;
    if (typeof window === "undefined" || !window.PublicKeyCredential || !navigator.credentials) {
      setKeyProblem("unsupported");
      return;
    }
    try {
      const credential = await navigator.credentials.get(requestOptions(options));
      if (!credential) throw new Error("no credential");
      send({ intent: "passkey", credential: JSON.stringify(assertionJSON(credential as unknown as Parameters<typeof assertionJSON>[0])) });
    } catch {
      setKeyProblem("cancelled");
    }
  }

  // The browser asks for the passkey or security key as soon as the step
  // shows, once per answer from the API.
  useEffect(() => {
    if ((step === "passkey" || step === "security_key") && view.webauthn && startedFor.current !== view && !view.error) {
      startedFor.current = view;
      void askForKey(view.webauthn);
    }
    // askForKey only reads view, which is the dependency.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, step]);

  // Done: the browser goes to the callback itself (see SignInView).
  useEffect(() => {
    if (view.step === "done" && view.callbackUrl) window.location.assign(view.callbackUrl);
  }, [view]);

  const error = view.error ? t(`errors.${view.error}`) : keyProblem ? t(`errors.key_${keyProblem}`) : undefined;
  const restart = () => {
    setUsePassword(false);
    window.location.reload();
  };

  return (
    <div>
      {error && (
        <p role="alert" data-sign-in-error className="mb-5 rounded-[10px] border border-line bg-panel px-3.5 py-3 text-sm">
          {error}
        </p>
      )}

      {step !== "email" && email && (
        <p className="mb-5 text-sm text-muted">
          {t("as", { email })}{" "}
          <button type="button" onClick={restart} className={linkButton}>
            {t("notYou")}
          </button>
        </p>
      )}

      {step === "email" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            setUsePassword(false);
            send({ intent: "start", authRequest, email });
          }}
        >
          <label htmlFor="email" className={labelStyle}>
            {t("emailLabel")}
          </label>
          <input
            id="email"
            name="email"
            type="email"
            required
            maxLength={200}
            autoComplete="username"
            autoFocus
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            className={inputStyle}
          />
          <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : t("continue")}
          </button>
        </form>
      )}

      {step === "password" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const password = new FormData(e.currentTarget).get("password");
            send({ intent: "password", password: typeof password === "string" ? password : "" });
          }}
        >
          {/* For password managers: the account this password is for. */}
          <input type="email" name="username" autoComplete="username" value={email} readOnly hidden />
          <label htmlFor="password" className={labelStyle}>
            {t("passwordLabel")}
          </label>
          <input id="password" name="password" type="password" required maxLength={1000} autoComplete="current-password" autoFocus className={inputStyle} />
          <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : t("logIn")}
          </button>
        </form>
      )}

      {(step === "passkey" || step === "security_key") && (
        <div>
          <p className="text-[15px]">{step === "passkey" ? t("passkeyPrompt") : t("securityKeyPrompt")}</p>
          <button type="button" disabled={pending} onClick={() => void askForKey(view.webauthn)} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : step === "passkey" ? t("passkeyButton") : t("securityKeyButton")}
          </button>
          {view.step === "passkey" && view.passwordAllowed && (
            <button type="button" onClick={() => setUsePassword(true)} className={`${secondaryButton} mt-3`}>
              {t("usePassword")}
            </button>
          )}
        </div>
      )}

      {step === "code" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const code = new FormData(e.currentTarget).get("code");
            send({ intent: "code", code: typeof code === "string" ? code : "" });
          }}
        >
          <label htmlFor="code" className={labelStyle}>
            {t("codeLabel")}
          </label>
          <p className="mb-2 text-sm text-muted">{t("codeHelp")}</p>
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
            {pending ? t("working") : t("continue")}
          </button>
        </form>
      )}

      {step === "done" && <p className="text-[15px]">{t("done")}</p>}

      {step === "setup_required" && (
        <div>
          <p className="text-[15px]">{t("setupRequired")}</p>
          <Link href="/contact" className={`${secondaryButton} mt-5`}>
            {t("contact")}
          </Link>
        </div>
      )}

      <p className="mt-4 text-[13px] leading-5 text-muted">{t("note")}</p>
    </div>
  );
}
