"use client";

import { useLocale, useTranslations } from "next-intl";
import { type FormEvent, useEffect, useState } from "react";

import { inputStyle } from "@/components/auth/fields";
import { Row } from "@/components/waitlist/waitlist-form";
import type { components } from "@/lib/api/schema.gen";
import { pictureLink } from "@/lib/forms/forms";
import { fieldProblems, type Problem, publicApi, paragraphs, type SignupField } from "@/lib/public-api";

import { buttonStyle, Notice, PublicPage } from "./public-page";

type PublicSignupForm = components["schemas"]["PublicSignupForm"];

type Load = { status: "loading" } | { status: "missing" } | { status: "failed" } | { status: "ready"; form: PublicSignupForm };

type Send =
  | { status: "idle" }
  | { status: "sending" }
  | { status: "invalid"; problems: Partial<Record<SignupField, Problem>> }
  | { status: "closed" | "busy" | "failed" }
  | { status: "done"; email: string };

// A tenant's signup form, at /{locale}/forms/{key}. The browser reads the
// form and sends the signup to the API itself. Nothing is added until the
// person follows the link emailed to them. `embed` is the same form inside
// another website's frame, at /{locale}/forms/{key}/embed (decision 0045).
export function SignupForm({ formKey, embed = false }: { formKey: string; embed?: boolean }) {
  const t = useTranslations("SignupForm");
  const [api] = useState(publicApi);
  const [load, setLoad] = useState<Load>({ status: "loading" });

  useEffect(() => {
    if (!api) return;
    let live = true;
    api
      .GET("/v1/signup-form", { params: { query: { key: formKey } } })
      .then(({ data, response }) => {
        if (!live) return;
        if (data) setLoad({ status: "ready", form: data });
        else setLoad({ status: response.status === 404 ? "missing" : "failed" });
      })
      .catch(() => live && setLoad({ status: "failed" }));
    return () => {
      live = false;
    };
  }, [api, formKey]);

  const shown: Load = api ? load : { status: "failed" };
  switch (shown.status) {
    case "loading":
      return (
        <PublicPage localeHref={embed ? undefined : `/forms/${formKey}`} embed={embed}>
          <p role="status" className="text-[15px] text-muted">
            {t("loading")}
          </p>
        </PublicPage>
      );
    case "missing":
    case "failed":
      return (
        <PublicPage localeHref={embed ? undefined : `/forms/${formKey}`} embed={embed}>
          <Notice title={t(`${shown.status}.title`)} body={t(`${shown.status}.body`)} />
        </PublicPage>
      );
    case "ready":
      return (
        <PublicPage localeHref={embed ? undefined : `/forms/${formKey}`} organisation={shown.form.organisation} embed={embed}>
          <Filled form={shown.form} />
        </PublicPage>
      );
  }
}

function Filled({ form }: { form: PublicSignupForm }) {
  const t = useTranslations("SignupForm");
  const locale = useLocale() === "fr" ? "fr" : "en";
  const content = form[locale];
  const organisation = form.organisation.name;
  const [send, setSend] = useState<Send>({ status: "idle" });

  if (send.status === "done") {
    return <Notice done title={t("done.title")} body={t("done.body", { email: send.email, organisation })} />;
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const api = publicApi();
    if (!api) return setSend({ status: "failed" });
    const data = new FormData(event.currentTarget);
    const text = (name: string) => String(data.get(name) ?? "").trim();
    const email = text("email");
    setSend({ status: "sending" });
    try {
      const { error, response } = await api.POST("/v1/signup", {
        params: { query: { key: form.key } },
        body: {
          first_name: text("first_name"),
          last_name: text("last_name") || undefined,
          email,
          phone: (form.ask_phone && text("phone")) || undefined,
          language: locale,
          consent: data.get("consent") === "on",
          website: text("website") || undefined,
        },
      });
      if (response.status === 202) setSend({ status: "done", email });
      else if (response.status === 422) setSend({ status: "invalid", problems: fieldProblems(error) });
      else if (response.status === 404) setSend({ status: "closed" });
      else if (response.status === 429) setSend({ status: "busy" });
      else setSend({ status: "failed" });
    } catch {
      setSend({ status: "failed" });
    }
  }

  const problems = send.status === "invalid" ? send.problems : {};
  const error = (field: SignupField) => {
    const problem = problems[field];
    if (!problem) return undefined;
    if (problem === "required") return t("errors.required");
    return field === "email" || field === "phone" || field === "consent" ? t(`errors.${field}`) : t("errors.invalid");
  };
  const input = (a: { id: string; describedBy?: string; invalid: boolean }) => ({
    id: a.id,
    "aria-invalid": a.invalid || undefined,
    "aria-describedby": a.describedBy,
    className: inputStyle,
  });
  const general =
    send.status === "closed" || send.status === "busy" || send.status === "failed"
      ? t(`errors.${send.status}`)
      : send.status === "invalid" && Object.keys(problems).length === 0
        ? t("errors.failed")
        : undefined;

  const picture = form.picture;
  return (
    <>
      {picture && (
        // eslint-disable-next-line @next/next/no-img-element -- served by the API, not this app
        <img
          src={pictureLink(process.env.NEXT_PUBLIC_API_URL ?? "", form.key, picture.id)}
          alt={content.picture_alt ?? ""}
          width={picture.width}
          height={picture.height}
          className="-mx-7 -mt-7 mb-6 block h-auto max-h-[320px] w-[calc(100%+3.5rem)] max-w-none rounded-t-[18px] object-cover sm:-mx-9 sm:-mt-9 sm:w-[calc(100%+4.5rem)]"
        />
      )}
      <p className="text-[13px] font-medium text-muted">{organisation}</p>
      <h1 className="mt-1 text-[28px] leading-[34px] font-medium tracking-[-0.03em] text-balance">{content.title}</h1>
      {paragraphs(content.intro).map((p, i) => (
        <p key={i} className="mt-3 text-[15px] leading-[22px] whitespace-pre-line text-muted">
          {p}
        </p>
      ))}

      <form onSubmit={submit} className="mt-7 grid gap-4">
        {/* Hidden from people; programs that fill in forms fill it in. */}
        <div aria-hidden="true" className="absolute -left-[9999px] h-px w-px overflow-hidden">
          <label>
            Website
            <input type="text" name="website" tabIndex={-1} autoComplete="off" />
          </label>
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <Row label={t("firstName")} error={error("first_name")}>
            {(a) => <input {...input(a)} name="first_name" autoComplete="given-name" required maxLength={100} />}
          </Row>
          <Row label={t("lastName")} optional={t("optional")} error={error("last_name")}>
            {(a) => <input {...input(a)} name="last_name" autoComplete="family-name" maxLength={100} />}
          </Row>
        </div>
        <Row label={t("email")} error={error("email")}>
          {(a) => <input {...input(a)} name="email" type="email" autoComplete="email" required maxLength={254} />}
        </Row>
        {form.ask_phone && (
          <Row label={t("phone")} optional={t("optional")} error={error("phone")}>
            {(a) => <input {...input(a)} name="phone" type="tel" autoComplete="tel" maxLength={40} />}
          </Row>
        )}

        <div>
          <label className="flex items-start gap-2.5 text-[13px] leading-5 text-muted">
            <input
              type="checkbox"
              name="consent"
              required
              aria-invalid={Boolean(problems.consent) || undefined}
              aria-describedby={problems.consent ? "consent-error" : undefined}
              className="mt-0.5 size-4 shrink-0 accent-ink"
            />
            {t("consent", { organisation })}
          </label>
          {problems.consent && (
            <p id="consent-error" className="mt-1.5 text-[13px] text-bad">
              {error("consent")}
            </p>
          )}
        </div>

        {general && (
          <p role="alert" className="rounded-[10px] bg-bad/[0.06] px-3.5 py-2.5 text-[13px] text-bad">
            {general}
          </p>
        )}

        <button type="submit" disabled={send.status === "sending"} className={`mt-1 ${buttonStyle}`}>
          {send.status === "sending" ? t("sending") : t("submit")}
        </button>
      </form>
    </>
  );
}
