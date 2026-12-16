"use client";

import { useTranslations } from "next-intl";
import { type FormEvent, useEffect, useState, useSyncExternalStore } from "react";

import { inputStyle } from "@/components/auth/fields";
import { openHelcimPay } from "@/lib/billing/helcim-pay";
import { checkPayer, formatCents, MAX_PAYER_EMAIL, MAX_PAYER_NAME, type PayerProblem, type PaymentCheckout, type PaymentLink, readPayToken } from "@/lib/payments/payments";
import { publicApi } from "@/lib/public-api";

import { buttonStyle, Notice, PublicPage } from "./public-page";
import { Row } from "./row";

type Load = { status: "loading" } | { status: "missing" | "failed" } | { status: "ready"; link: PaymentLink };

type Pay =
  | { status: "idle" }
  | { status: "working" }
  | { status: "standIn"; checkout: PaymentCheckout }
  | { status: "invalid"; problems: Partial<Record<PayerProblem, PayerProblem>> }
  | { status: "declined" | "formError" | "notTaking" | "busy" | "unavailable" | "failed" }
  /** Helcim took the card but the API could not confirm it yet: its check job will. */
  | { status: "unconfirmed" };

const noSubscription = () => () => {};

// The page behind a payment link, /{locale}/pay#<token> (decision 0088).
// The token stays in the fragment, so it never reaches a server log. The
// browser reads the link, starts an attempt, opens Helcim's card form
// over the page and sends back the transaction id Helcim gives it; the
// API reads that transaction from Helcim before it records anything.
// Card numbers never reach Writ.
export function PayLink() {
  const hash = useSyncExternalStore(
    noSubscription,
    () => window.location.hash,
    () => null,
  );
  const token = hash === null ? null : readPayToken(hash);
  const [api] = useState(publicApi);
  const [load, setLoad] = useState<Load>({ status: "loading" });

  useEffect(() => {
    if (!token || !api) return;
    let live = true;
    api
      .POST("/v1/payment/preview", { body: { token } })
      .then(({ data, response }) => {
        if (!live) return;
        if (data) setLoad({ status: "ready", link: data });
        else setLoad({ status: response.status === 404 ? "missing" : "failed" });
      })
      .catch(() => live && setLoad({ status: "failed" }));
    return () => {
      live = false;
    };
  }, [token, api]);

  let shown: Load = load;
  if (hash !== null && !token) shown = { status: "missing" };
  else if (hash !== null && !api) shown = { status: "failed" };

  return <PublicPage>{shown.status === "ready" && token ? <Ready token={token} initial={shown.link} /> : <Waiting status={shown.status} />}</PublicPage>;
}

function Waiting({ status }: { status: "loading" | "missing" | "failed" | "ready" }) {
  const t = useTranslations("PayPage");
  if (status === "missing") return <Notice title={t("missing.title")} body={t("missing.body")} />;
  if (status === "failed") return <Notice title={t("failed.title")} body={t("failed.body")} />;
  return (
    <p role="status" className="text-[15px] text-muted">
      {t("loading")}
    </p>
  );
}

function Ready({ token, initial }: { token: string; initial: PaymentLink }) {
  const t = useTranslations("PayPage");
  const [link, setLink] = useState(initial);
  const [pay, setPay] = useState<Pay>({ status: "idle" });
  const amount = formatCents(link.amount_cents, link.language);
  const organisation = link.workspace_name;
  // A monthly link takes the first month here; Helcim keeps the card for
  // the next ones (decision 0089).
  const monthly = link.kind === "monthly";

  if (link.status === "paid") return <Notice done title={t("paid.title")} body={t(monthly ? "paid.monthlyBody" : "paid.body", { organisation, amount })} />;
  if (link.status === "expired") return <Notice title={t("expired.title")} body={t("expired.body", { organisation })} />;
  if (pay.status === "unconfirmed") return <Notice title={t("unconfirmed.title")} body={t("unconfirmed.body", { organisation })} />;

  const api = publicApi();

  // Sends Helcim's transaction id back; the API checks it with Helcim.
  async function finish(checkout: PaymentCheckout, transactionId: string) {
    if (!api) return setPay({ status: "unconfirmed" });
    try {
      const { data, error, response } = await api.POST("/v1/payment/finish", { body: { token, checkout_id: checkout.checkout_id, transaction_id: transactionId } });
      if (data) {
        setLink(data);
        setPay({ status: "idle" });
      } else if (response.status === 409 && error?.code === "checkout_failed") setPay({ status: "declined" });
      else if (response.status === 409) setLink((l) => ({ ...l, status: "expired" }));
      else setPay({ status: "unconfirmed" });
    } catch {
      setPay({ status: "unconfirmed" });
    }
  }

  async function start(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!api) return setPay({ status: "failed" });
    const data = new FormData(event.currentTarget);
    let payer: { payer_name?: string; payer_email?: string } = {};
    if (link.asks_payer) {
      const checked = checkPayer({ name: String(data.get("payer_name") ?? ""), email: String(data.get("payer_email") ?? "") });
      if (!checked.ok) return setPay({ status: "invalid", problems: checked.problems });
      payer = { payer_email: checked.email, ...(checked.name ? { payer_name: checked.name } : {}) };
    }
    setPay({ status: "working" });
    let checkout: PaymentCheckout;
    try {
      const { data: started, error, response } = await api.POST("/v1/payment/checkout", { body: { token, ...payer } });
      if (!started) {
        if (response.status === 404) return setLink((l) => ({ ...l, status: "expired" }));
        if (response.status === 409 && error?.code === "payment_closed") return setLink((l) => ({ ...l, status: "expired" }));
        // The workspace has no Helcim account connected just now.
        if (response.status === 409) return setPay({ status: "notTaking" });
        if (response.status === 422) {
          const problems: Partial<Record<PayerProblem, PayerProblem>> = {};
          for (const d of error?.details ?? []) {
            if (d.field === "payer_email") problems.email = "email";
            if (d.field === "payer_name") problems.name = "name";
          }
          return setPay(Object.keys(problems).length ? { status: "invalid", problems } : { status: "failed" });
        }
        if (response.status === 429) return setPay({ status: "busy" });
        if (response.status === 503) return setPay({ status: "unavailable" });
        return setPay({ status: "failed" });
      }
      checkout = started;
    } catch {
      return setPay({ status: "failed" });
    }
    if (checkout.stand_in) return setPay({ status: "standIn", checkout });
    let result;
    try {
      result = await openHelcimPay(checkout.checkout_token);
    } catch {
      return setPay({ status: "formError" });
    }
    if (result.kind === "success") await finish(checkout, result.transactionId);
    else setPay(result.kind === "declined" ? { status: "declined" } : { status: "idle" });
  }

  const problems = pay.status === "invalid" ? pay.problems : {};
  let general: string | undefined;
  if (pay.status === "notTaking") general = t("errors.notTaking", { organisation });
  else if (pay.status === "declined" || pay.status === "formError" || pay.status === "busy" || pay.status === "unavailable" || pay.status === "failed") general = t(`errors.${pay.status}`);
  const input = (a: { id: string; describedBy?: string; invalid: boolean }) => ({
    id: a.id,
    "aria-invalid": a.invalid || undefined,
    "aria-describedby": a.describedBy,
    className: inputStyle,
  });

  return (
    <>
      <p className="text-[13px] font-medium text-muted">{organisation}</p>
      <h1 className="mt-1 text-[28px] leading-[34px] font-medium tracking-[-0.03em] text-balance">{link.description}</h1>
      <p className="mt-3 text-[32px] leading-[38px] font-medium tracking-[-0.02em]">{amount}</p>
      <p className="mt-1 text-[13px] text-muted">{monthly ? t("monthly", { organisation }) : t("once")}</p>

      {pay.status === "standIn" ? (
        <div className="mt-7 flex flex-col gap-3 rounded-[12px] bg-panel p-4" role="status">
          <p className="text-[15px] leading-[22px]">{t("standIn.body")}</p>
          <div className="flex flex-col gap-2 sm:flex-row">
            <button type="button" className={buttonStyle} onClick={() => void finish(pay.checkout, pay.checkout.checkout_token)}>
              {t("standIn.finish")}
            </button>
            <button type="button" className="h-11 w-full rounded-full text-[15px] font-medium ring-1 ring-line" onClick={() => setPay({ status: "idle" })}>
              {t("standIn.cancel")}
            </button>
          </div>
        </div>
      ) : (
        <form onSubmit={start} noValidate className="mt-7 grid gap-4">
          {link.asks_payer && (
            <>
              <Row label={t("name")} optional={t("optional")} error={problems.name && t("errors.name")}>
                {(a) => <input {...input(a)} name="payer_name" autoComplete="name" maxLength={MAX_PAYER_NAME} />}
              </Row>
              <Row label={t("email")} error={problems.email && t("errors.email")}>
                {(a) => <input {...input(a)} name="payer_email" type="email" autoComplete="email" required maxLength={MAX_PAYER_EMAIL} />}
              </Row>
              <p className="text-[13px] leading-5 text-muted">{t("payerHint", { organisation })}</p>
            </>
          )}
          {general && (
            <p role="alert" className="text-[14px] text-bad">
              {general}
            </p>
          )}
          <button type="submit" className={buttonStyle} disabled={pay.status === "working"}>
            {pay.status === "working" ? t("working") : t("pay", { amount })}
          </button>
          <p className="text-[13px] leading-5 text-muted">{t(monthly ? "helcimMonthly" : "helcim")}</p>
        </form>
      )}
    </>
  );
}
