"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { useForm } from "react-hook-form";

import { Button } from "@/components/app/button";
import { Field, Input, Select } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { checkRequest, MAX_DESCRIPTION, type PaymentKind, type RequestProblem } from "@/lib/payments/payments";

type Request = (locale: string, input: unknown) => Promise<ActionResult<{ id: string; url: string | null }>>;
type Values = { amount: string; kind: PaymentKind; description: string; language: "en" | "fr" };

/**
 * Asking for a payment (decision 0057): an amount, once or monthly, and
 * what it is for, as a link to Stripe's page to send however the team
 * likes. With a person, it is theirs whoever pays.
 */
export function RequestPayment({ request, personId }: { request: Request; personId?: string }) {
  const t = useTranslations("App.payments.request");
  const locale = useLocale();
  const run = useAction(request);
  const form = useForm<Values>({ defaultValues: { amount: "", kind: "one_off", description: "", language: locale === "fr" ? "fr" : "en" } });
  const [problems, setProblems] = useState<Partial<Record<"amount" | "description", RequestProblem>>>({});
  const [link, setLink] = useState<string | null>(null);

  const submit = form.handleSubmit(async (v) => {
    const checked = checkRequest(v);
    if (!checked.ok) {
      setProblems(checked.problems);
      return;
    }
    setProblems({});
    const result = await run.run(
      [locale, { amount_cents: checked.cents, kind: v.kind, description: checked.description, language: v.language, ...(personId ? { person_id: personId } : {}) }],
      t("made"),
      { payment_account_required: t("notReady") },
    );
    if (result.ok) {
      setLink(result.data.url);
      form.reset({ ...v, amount: "", description: "" });
    }
  });

  return (
    <div className="flex flex-col gap-5">
      <form onSubmit={submit} noValidate className="grid gap-4 sm:grid-cols-2">
        <Field label={t("amount")} hint={t("amountHint")} error={problems.amount && t(`problems.${problems.amount}`)}>
          {(ids) => <Input inputMode="decimal" autoComplete="off" {...ids} {...form.register("amount")} />}
        </Field>
        <Field label={t("kind")}>
          {(ids) => (
            <Select {...ids} {...form.register("kind")}>
              <option value="one_off">{t("kinds.one_off")}</option>
              <option value="monthly">{t("kinds.monthly")}</option>
            </Select>
          )}
        </Field>
        <Field label={t("description")} hint={t("descriptionHint")} error={problems.description && t(`problems.${problems.description}`)} className="sm:col-span-2">
          {(ids) => <Input maxLength={MAX_DESCRIPTION} {...ids} {...form.register("description")} />}
        </Field>
        <Field label={t("language")} hint={t("languageHint")}>
          {(ids) => (
            <Select {...ids} {...form.register("language")}>
              <option value="en">English</option>
              <option value="fr">Français</option>
            </Select>
          )}
        </Field>
        <div className="flex items-end justify-end">
          <Button type="submit" variant="primary" pending={run.pending}>
            {t("make")}
          </Button>
        </div>
      </form>
      {link && <PaymentLink url={link} />}
    </div>
  );
}

/** A payment link to copy or open, until it is paid or expires. */
export function PaymentLink({ url, compact = false }: { url: string; compact?: boolean }) {
  const t = useTranslations("App.payments.link");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };
  if (compact) {
    return (
      <Button size="sm" variant="ghost" onClick={copy} aria-live="polite">
        {copied ? t("copied") : t("copy")}
      </Button>
    );
  }
  return (
    <div className="flex flex-col gap-1.5 rounded-xl bg-panel p-4">
      <span className="text-[13px] font-medium text-ink/80">{t("label")}</span>
      <div className="flex gap-2">
        <Input readOnly value={url} aria-label={t("label")} onFocus={(e) => e.currentTarget.select()} className="font-mono text-[12.5px]" />
        <Button onClick={copy} aria-live="polite">
          {copied ? t("copied") : t("copy")}
        </Button>
      </div>
      <p className="text-[12.5px] text-muted">{t("hint")}</p>
    </div>
  );
}
