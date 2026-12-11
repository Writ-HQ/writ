"use client";

import { useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useRef, useState } from "react";

import { signInStep } from "@/app/[locale]/login/actions";
import { inputStyle } from "@/components/auth/fields";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import { FORGOT_PASSWORD_PAGE } from "@/lib/auth/paths";
import {
  assertionJSON,
  attestationJSON,
  creationOptions,
  requestOptions,
  type SetupMethod,
  type SignInView,
} from "@/lib/auth/sign-in-steps";

const labelStyle = "mb-1.5 block text-sm font-medium";
const linkButton = "text-sm font-medium text-ink underline-offset-4 hover:underline";

type Props = {
  authRequest: string;
  /** Where the sign-in has got to, after creating an account; the email otherwise. */
  initial?: SignInView;
  initialEmail?: string;
};

// Writ's own sign-in (decision 0069): email, then a passkey or a password,
// then an authenticator app code or a security key, each checked by the
// API through a server action. An account without a second step adds one
// here (phase 2). The email is kept only in this component, to show whose
// sign-in it is.

const SETUP_LABELS = {
  passkey: ["setupPasskey", "setupPasskeyHelp"],
  authenticator_app: ["setupApp", "setupAppHelp"],
  security_key: ["setupSecurityKey", "setupSecurityKeyHelp"],
} as const satisfies Record<SetupMethod, readonly [string, string]>;

export function OwnSignInForm({ authRequest, initial, initialEmail }: Props) {
  const t = useTranslations("Auth.signIn");
  const [view, dispatch, pending] = useActionState(signInStep, initial ?? ({ step: "email" } satisfies SignInView as SignInView));
  const [email, setEmail] = useState(initialEmail ?? "");
  // "Use my password instead" from the passkey step: the state allows it.
  const [usePassword, setUsePassword] = useState(false);
  const [keyProblem, setKeyProblem] = useState<"cancelled" | "unsupported" | undefined>();
  // "Choose another way" while adding a second step: back to the choice.
  const [chooseAgain, setChooseAgain] = useState(false);
  const step =
    usePassword && view.step === "passkey" ? "password" : chooseAgain && view.step === "setup" ? "setup_required" : view.step;
  const startedFor = useRef<object | null>(null);

  function send(fields: Record<string, string>) {
    const form = new FormData();
    for (const [k, v] of Object.entries(fields)) form.set(k, v);
    setKeyProblem(undefined);
    setChooseAgain(false);
    startTransition(() => dispatch(form));
  }

  function webAuthnAvailable(): boolean {
    if (typeof window !== "undefined" && window.PublicKeyCredential && navigator.credentials) return true;
    setKeyProblem("unsupported");
    return false;
  }

  // Adding a passkey or security key: only on a click, as some browsers
  // allow creating one only right after the person acts.
  async function createKey(options: Record<string, unknown> | undefined) {
    if (!options || !webAuthnAvailable()) return;
    try {
      const credential = await navigator.credentials.create(creationOptions(options));
      if (!credential) throw new Error("no credential");
      send({
        intent: "setup_finish",
        credential: JSON.stringify(attestationJSON(credential as unknown as Parameters<typeof attestationJSON>[0])),
      });
    } catch {
      setKeyProblem("cancelled");
    }
  }

  async function askForKey(options: Record<string, unknown> | undefined) {
    if (!options || !webAuthnAvailable()) return;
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
          <p className="mt-4">
            <Link href={FORGOT_PASSWORD_PAGE} className={linkButton}>
              {t("forgot")}
            </Link>
          </p>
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

      {step === "setup_required" && !view.setupMethods?.length && (
        <div>
          <p className="text-[15px]">{t("setupRequired")}</p>
          <Link href="/contact" className={`${secondaryButton} mt-5`}>
            {t("contact")}
          </Link>
        </div>
      )}

      {step === "setup_required" && !!view.setupMethods?.length && (
        <div>
          <p className="text-[15px]">{t("setupIntro")}</p>
          <ul className="mt-5 space-y-3">
            {view.setupMethods.map((method) => {
              const [label, help] = SETUP_LABELS[method];
              return (
                <li key={method}>
                  <button
                    type="button"
                    disabled={pending}
                    onClick={() => send({ intent: "setup", method })}
                    className="w-full rounded-[10px] border border-line px-4 py-3 text-left hover:bg-panel disabled:opacity-60"
                  >
                    <span className="block text-[15px] font-medium">{t(label)}</span>
                    <span className="mt-0.5 block text-sm text-muted">{t(help)}</span>
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      )}

      {step === "setup" && view.setup?.method === "authenticator_app" && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const code = new FormData(e.currentTarget).get("code");
            send({ intent: "setup_finish", code: typeof code === "string" ? code : "" });
          }}
        >
          <p className="text-[15px]">{t("setupAppScan")}</p>
          {view.setup.qr && (
            // A data URL drawn on the server: nothing for next/image to optimise.
            // eslint-disable-next-line @next/next/no-img-element
            <img src={view.setup.qr} alt={t("setupAppQrAlt")} width={192} height={192} className="mx-auto my-5 bg-white" />
          )}
          <p className="text-sm text-muted">{t("setupAppSecret")}</p>
          <p className="mb-5 mt-1 select-all break-all font-mono text-sm" data-totp-secret>
            {view.setup.secret}
          </p>
          <label htmlFor="setup-code" className={labelStyle}>
            {t("codeLabel")}
          </label>
          <input
            id="setup-code"
            name="code"
            required
            inputMode="numeric"
            pattern="[0-9 ]{6,7}"
            maxLength={7}
            autoComplete="one-time-code"
            className={inputStyle}
          />
          <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : t("setupAppFinish")}
          </button>
        </form>
      )}

      {step === "setup" && (view.setup?.method === "passkey" || view.setup?.method === "security_key") && (
        <div>
          <p className="text-[15px]">{view.setup.method === "passkey" ? t("setupPasskeyPrompt") : t("setupSecurityKeyPrompt")}</p>
          <button type="button" disabled={pending} onClick={() => void createKey(view.setup?.creation)} className={`${primaryButton} mt-5`}>
            {pending ? t("working") : view.setup.method === "passkey" ? t("setupPasskeyButton") : t("setupSecurityKeyButton")}
          </button>
        </div>
      )}

      {step === "setup" && (view.setupMethods?.length ?? 0) > 1 && (
        <button type="button" onClick={() => setChooseAgain(true)} className={`${secondaryButton} mt-3`}>
          {t("setupOther")}
        </button>
      )}

      <p className="mt-4 text-[13px] leading-5 text-muted">{t("note")}</p>
    </div>
  );
}
