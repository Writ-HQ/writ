"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { type FormEvent, useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { controlStyle, Field } from "@/components/app/field";
import { PasswordInput } from "@/components/auth/password-input";
import { Card } from "@/components/dashboard/kit";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { MAX_TOKEN, type PaymentAccount } from "@/lib/payments/payments";

type Actions = {
  connect: (locale: string, token: unknown) => Promise<ActionResult<PaymentAccount>>;
  disconnect: (locale: string) => Promise<ActionResult>;
};

/**
 * The workspace's own Helcim account (decision 0088): an owner pastes an
 * API token made in Helcim, which the API checks with Helcim and keeps
 * sealed; only its last four characters come back. Owners connect,
 * replace and disconnect; others see where it stands.
 */
export function PaymentAccountCard({ account, canManage, siteAddress, actions }: { account: PaymentAccount; canManage: boolean; siteAddress: string | null; actions: Actions }) {
  const t = useTranslations("App.payments.account");
  const format = useFormatter();
  const connected = account.status === "active";
  const [replacing, setReplacing] = useState(false);
  const disconnect = useAction(actions.disconnect);
  const locale = useLocale();

  return (
    <Card title={t("title")} hint={t("hint")}>
      <div className="flex flex-col gap-4 text-[15.5px]">
        <p role="status" className="flex items-center gap-2">
          <span className={`size-2 rounded-full ${connected ? "bg-good" : "bg-ink/25"}`} aria-hidden />
          <span className="font-medium">{t(`status.${account.status}`)}</span>
        </p>
        <p className="text-muted">{t(`explain.${account.status}`)}</p>
        {connected && (
          <p className="text-[14px] text-muted">
            {account.token_hint && t("tokenHint", { hint: account.token_hint })}
            {account.token_hint && account.connected_at && " · "}
            {account.connected_at && t("connectedAt", { when: format.dateTime(new Date(account.connected_at), { dateStyle: "medium" }) })}
          </p>
        )}
        {!canManage ? (
          <p className="text-[15px] text-muted">{t("askOwner")}</p>
        ) : connected && !replacing ? (
          <div className="flex flex-wrap gap-2">
            <Button onClick={() => setReplacing(true)}>{t("replace")}</Button>
            <ConfirmButton
              variant="danger-ghost"
              size="md"
              title={t("disconnectTitle")}
              description={t("disconnectBody")}
              confirmLabel={t("disconnect")}
              danger
              onConfirm={async () => (await disconnect.run([locale], t("disconnected"))).ok}
            >
              {t("disconnect")}
            </ConfirmButton>
          </div>
        ) : (
          <>
            <TokenForm connect={actions.connect} replacing={connected} onDone={() => setReplacing(false)} />
            <HowTo siteAddress={siteAddress} />
          </>
        )}
        <p className="text-[14px] leading-[1.5] text-muted">{t("helcim")}</p>
      </div>
    </Card>
  );
}

/** Pasting the token. It is never shown again once sent. */
function TokenForm({ connect, replacing, onDone }: { connect: Actions["connect"]; replacing: boolean; onDone: () => void }) {
  const t = useTranslations("App.payments.account");
  const locale = useLocale();
  const run = useAction(connect);
  const [token, setToken] = useState("");
  const [problem, setProblem] = useState(false);

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const trimmed = token.trim();
    if (!trimmed) {
      setProblem(true);
      return;
    }
    const result = await run.run([locale, trimmed], t("connected"), { validation_failed: t("refused"), service_unavailable: t("unavailable") });
    setProblem(!result.ok && result.error === "validation_failed");
    if (result.ok) {
      setToken("");
      onDone();
    }
  };

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-3">
      <Field label={t("token")} hint={t("tokenFieldHint")} error={problem ? t("refused") : undefined}>
        {(ids) => (
          <PasswordInput
            autoComplete="off"
            maxLength={MAX_TOKEN}
            value={token}
            onChange={(e) => setToken(e.currentTarget.value)}
            className={cn(controlStyle, "font-mono text-[14px]")}
            {...ids}
          />
        )}
      </Field>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" variant="primary" pending={run.pending}>
          {replacing ? t("replaceSubmit") : t("connect")}
        </Button>
        {replacing && (
          <Button onClick={onDone} disabled={run.pending}>
            {t("cancel")}
          </Button>
        )}
      </div>
    </form>
  );
}

/** Where the token comes from in Helcim, and what it must allow. */
function HowTo({ siteAddress }: { siteAddress: string | null }) {
  const t = useTranslations("App.payments.account.howTo");
  return (
    <details className="rounded-xl bg-panel p-4 text-[15px]">
      <summary className="cursor-pointer font-medium">{t("title")}</summary>
      <ol className="mt-3 flex list-decimal flex-col gap-2 pl-5 leading-[1.5]">
        <li>{t("s1")}</li>
        <li>{t("s2")}</li>
        <li>
          {t("s3")}
          {siteAddress && (
            <>
              {" "}
              <code className="rounded bg-ink/5 px-1.5 py-0.5 font-mono text-[14px]">{siteAddress}</code>
            </>
          )}
        </li>
        <li>{t("s4")}</li>
        <li>{t("s5")}</li>
      </ol>
    </details>
  );
}
