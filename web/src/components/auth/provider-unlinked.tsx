"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { inputStyle } from "@/components/auth/fields";
import { PROVIDER_NAMES } from "@/components/auth/provider-buttons";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { TermsDialog } from "@/components/auth/terms-dialog";
import { useInvitation } from "@/components/auth/use-invitation";
import type { ProviderIdentity } from "@/lib/auth/sign-in-steps";

const labelStyle = "mb-1.5 block text-sm font-medium";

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
  const [choice, setChoice] = useState<"connect" | "create" | undefined>();
  const [person, setPerson] = useState<Person>({ email: identity.email, givenName: identity.givenName, familyName: identity.familyName });
  const invitation = useInvitation();
  // Creating an account here asks for the terms first, as the sign-up form does (decision 0074).
  const [asking, setAsking] = useState(false);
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
          setAsking(true);
        }}
      >
        <p className="text-[15px]">{t("providerCreateIntro", { provider })}</p>
        {field("givenName", tu("givenName"), "text", "given-name", 100)}
        {field("familyName", tu("familyName"), "text", "family-name", 100)}
        {field("email", tu("email"), "email", "email", 200)}
        <button type="submit" disabled={pending} className={`${primaryButton} mt-5`}>
          {pending ? tu("working") : tu("create")}
        </button>
        {other}
        <TermsDialog open={asking} onOpenChange={setAsking} onAgree={() => onCreate(person)} />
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
