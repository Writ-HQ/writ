"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Field, Input, Select } from "@/components/app/field";
import { parseWritInvitation } from "@/lib/admin/invitations";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/** Invites one address to Writ (decision 0105). Inviting it again replaces the link. */
export function InviteToWrit({ invite }: { invite: (locale: string, input: unknown) => Promise<ActionResult> }) {
  const t = useTranslations("App.admin.invitations");
  const locale = useLocale();
  const { run, pending } = useAction(invite);
  const [email, setEmail] = useState("");
  const [language, setLanguage] = useState(locale);
  const [bad, setBad] = useState(false);
  return (
    <form
      noValidate
      className="flex flex-wrap items-start gap-3 rounded-[20px] bg-white p-5 ring-1 ring-line"
      onSubmit={async (e) => {
        e.preventDefault();
        const input = parseWritInvitation({ email, language });
        setBad(!input);
        if (!input) return;
        const result = await run([locale, input], t("invited", { email: input.email }));
        if (result.ok) setEmail("");
        else if (result.fields?.email) setBad(true);
      }}
    >
      <Field label={t("email")} error={bad ? t("emailInvalid") : undefined} className="min-w-64 flex-1">
        {(props) => <Input {...props} type="email" autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} />}
      </Field>
      <Field label={t("language")}>
        {(props) => (
          <Select {...props} value={language} onChange={(e) => setLanguage(e.target.value === "fr" ? "fr" : "en")}>
            <option value="en">{t("languages.en")}</option>
            <option value="fr">{t("languages.fr")}</option>
          </Select>
        )}
      </Field>
      <Button type="submit" variant="primary" pending={pending} className="mt-7">
        {t("invite")}
      </Button>
    </form>
  );
}

export function RevokeWritInvitation({ id, email, revoke }: { id: string; email: string; revoke: (locale: string, id: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.admin.invitations");
  const locale = useLocale();
  const { run } = useAction(revoke);
  return (
    <ConfirmButton
      title={t("revokeTitle", { email })}
      description={t("revokeBody")}
      confirmLabel={t("revoke")}
      onConfirm={async () => (await run([locale, id], t("revoked"), { not_found: t("gone") })).ok}
    >
      {t("revoke")}
    </ConfirmButton>
  );
}
