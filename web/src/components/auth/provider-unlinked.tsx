"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { inputStyle } from "@/components/auth/fields";
import { PROVIDER_NAMES } from "@/components/auth/provider-buttons";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { useInvitation } from "@/components/auth/use-invitation";
import { Link } from "@/i18n/navigation";
import type { ProviderIdentity } from "@/lib/auth/sign-in-steps";

const labelStyle = "mb-1.5 block text-sm font-medium";
const linkStyle = "font-medium text-ink underline underline-offset-4";

export type Person = { email: string; givenName: string; familyName: string };

type Props = {
  identity: ProviderIdentity;
  pending: boolean;
  onConnect: (email: string) => void;
  onCreate: (person: Person) => void;
};

// A Google, Microsoft or Facebook account connected to no Writ account:
// its owner logs in to theirs to connect it, or creates one. Nothing here
// says whether their address has a Writ account.
export function ProviderUnlinked({ identity, pending, onConnect, onCreate }: Props) {
  const t = useTranslations("Auth.signIn");
  const tu = useTranslations("Auth.signUp");
  const ts = useTranslations("Auth.signup");
  const [choice, setChoice] = useState<"connect" | "create" | undefined>();
  const [person, setPerson] = useState<Person>({ email: identity.email, givenName: identity.givenName, familyName: identity.familyName });
  const invitation = useInvitation();
  const provider = PROVIDER_NAMES[identity.provider];

  const field = (name: keyof Person, label: string, type: string, autoComplete: string, maxLength: number) => (
    <div className="mt-5">
      <label htmlFor={`provider-${name}`} className={labelStyle}>
        {label}
      </label>
      <input
        id={`provider-${name}`}
        name={name}
        type={type}
        required
        maxLength={maxLength}
        autoComplete={autoComplete}
        value={person[name]}
        onChange={(e) => setPerson((p) => ({ ...p, [name]: e.target.value }))}
        className={inputStyle}
      />
    </div>
  );
  const other = (
    <button type="button" onClick={() => setChoice(undefined)} className={`${secondaryButton} mt-3`}>
      {t("providerBack")}
    </button>
  );

  if (choice === "connect") {
    return (
      <form
        onSubmit={(e) => {
          e.preventDefault();
          onConnect(person.email);
        }}
      >
        <p className="text-[15px]">{t("providerConnectIntro", { provider })}</p>
        {field("email", t("emailLabel"), "email", "username", 200)}
        <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
          {pending ? t("working") : t("continue")}
        </button>
        {other}
      </form>
    );
  }
  if (choice === "create") {
    return (
      <form
        onSubmit={(e) => {
          e.preventDefault();
          onCreate(person);
        }}
      >
        <p className="text-[15px]">{t("providerCreateIntro", { provider })}</p>
        {field("givenName", tu("givenName"), "text", "given-name", 100)}
        {field("familyName", tu("familyName"), "text", "family-name", 100)}
        {field("email", tu("email"), "email", "email", 200)}
        <p className="mt-5 text-[13px] leading-5 text-muted">
          {ts.rich("terms", {
            terms: (chunks) => (
              <Link href="/terms" className={linkStyle}>
                {chunks}
              </Link>
            ),
            privacy: (chunks) => (
              <Link href="/privacy" className={linkStyle}>
                {chunks}
              </Link>
            ),
          })}
        </p>
        <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
          {pending ? tu("working") : tu("create")}
        </button>
        {other}
      </form>
    );
  }
  return (
    <div data-provider-unlinked>
      <p className="text-[15px]">{t("providerUnlinked", { provider })}</p>
      <button type="button" onClick={() => setChoice("connect")} className={`${primaryButton} mt-5`}>
        {t("providerConnect")}
      </button>
      {identity.signUpOpen || invitation ? (
        <button type="button" onClick={() => setChoice("create")} className={`${secondaryButton} mt-3`}>
          {t("providerCreate")}
        </button>
      ) : (
        <p className="mt-4 text-sm text-muted">{t("errors.closed")}</p>
      )}
    </div>
  );
}
