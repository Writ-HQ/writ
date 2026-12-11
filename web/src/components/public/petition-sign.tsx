"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { type FormEvent, useEffect, useState } from "react";

import { inputStyle } from "@/components/auth/fields";
import { Row } from "@/components/waitlist/waitlist-form";
import { COMMENT_MAX, NAME_MAX, POSTAL_CODE_MAX, petitionTitle, progress, signProblems, type PublicPetition, type SignField } from "@/lib/petitions/petitions";
import { paragraphs, publicApi } from "@/lib/public-api";

import { buttonStyle, Notice, PublicPage } from "./public-page";

type Load = { status: "loading" } | { status: "missing" } | { status: "failed" } | { status: "ready"; petition: PublicPetition };

type Send =
  | { status: "idle" }
  | { status: "sending" }
  | { status: "invalid"; problems: Partial<Record<SignField, "required" | "invalid">> }
  | { status: "closed" | "busy" | "unavailable" | "failed" }
  | { status: "done"; email: string };

// A petition's public page, at /{locale}/petitions/{key} (decision 0068).
// The browser reads the petition and sends the signature itself; nothing
// counts until the person follows the link emailed to them. `embed` is
// the same page inside another website's frame, at .../embed.
export function PetitionSign({ petitionKey, embed = false }: { petitionKey: string; embed?: boolean }) {
  const t = useTranslations("PetitionSign");
  const [api] = useState(publicApi);
  const [load, setLoad] = useState<Load>({ status: "loading" });

  useEffect(() => {
    if (!api) return;
    let live = true;
    api
      .GET("/v1/petition", { params: { query: { key: petitionKey } } })
      .then(({ data, response }) => {
        if (!live) return;
        if (data) setLoad({ status: "ready", petition: data });
        else setLoad({ status: response.status === 404 ? "missing" : "failed" });
      })
      .catch(() => live && setLoad({ status: "failed" }));
    return () => {
      live = false;
    };
  }, [api, petitionKey]);

  const shown: Load = api ? load : { status: "failed" };
  const localeHref = embed ? undefined : `/petitions/${petitionKey}`;
  switch (shown.status) {
    case "loading":
      return (
        <PublicPage localeHref={localeHref} embed={embed}>
          <p role="status" className="text-[15px] text-muted">
            {t("loading")}
          </p>
        </PublicPage>
      );
    case "missing":
    case "failed":
      return (
        <PublicPage localeHref={localeHref} embed={embed}>
          <Notice title={t(`${shown.status}.title`)} body={t(`${shown.status}.body`)} />
        </PublicPage>
      );
    case "ready":
      return (
        <PublicPage localeHref={localeHref} organisation={shown.petition.organisation} embed={embed}>
          <Filled petition={shown.petition} />
        </PublicPage>
      );
  }
}

function Filled({ petition }: { petition: PublicPetition }) {
  const t = useTranslations("PetitionSign");
  const format = useFormatter();
  const locale = useLocale() === "fr" ? "fr" : "en";
  const organisation = petition.organisation.name;
  const title = petitionTitle(petition, locale);
  const own = locale === "fr" ? petition.statement_fr : petition.statement_en;
  const statement = own.trim() ? own : locale === "fr" ? petition.statement_en : petition.statement_fr;
  const [send, setSend] = useState<Send>({ status: "idle" });

  if (send.status === "done") {
    return <Notice done title={t("done.title")} body={t("done.body", { email: send.email, title })} />;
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
      const { error, response } = await api.POST("/v1/petition/sign", {
        params: { query: { key: petition.key } },
        body: {
          first_name: text("first_name"),
          last_name: text("last_name"),
          email,
          language: locale,
          ...(petition.ask_postal_code ? { postal_code: text("postal_code") } : {}),
          ...(petition.ask_comment && text("comment") ? { comment: text("comment") } : {}),
          keep_informed: data.get("keep_informed") === "on",
          website: text("website") || undefined,
        },
      });
      if (response.status === 202) setSend({ status: "done", email });
      else if (response.status === 422) setSend({ status: "invalid", problems: signProblems(error) });
      else if (response.status === 404) setSend({ status: "closed" });
      else if (response.status === 429) setSend({ status: "busy" });
      else if (response.status === 503) setSend({ status: "unavailable" });
      else setSend({ status: "failed" });
    } catch {
      setSend({ status: "failed" });
    }
  }

  const problems = send.status === "invalid" ? send.problems : {};
  const error = (field: SignField) => {
    const problem = problems[field];
    if (!problem) return undefined;
    if (problem === "required") return t("errors.required");
    if (field === "email") return t("errors.email");
    if (field === "postal_code") return t("errors.postalCode");
    return t("errors.invalid");
  };
  const input = (a: { id: string; describedBy?: string; invalid: boolean }) => ({
    id: a.id,
    "aria-invalid": a.invalid || undefined,
    "aria-describedby": a.describedBy,
    className: inputStyle,
  });
  const general =
    send.status === "closed" || send.status === "busy" || send.status === "unavailable" || send.status === "failed"
      ? t(`errors.${send.status}`)
      : send.status === "invalid" && Object.keys(problems).length === 0
        ? t("errors.failed")
        : undefined;
  const percent = petition.signatures === null ? null : progress(petition.signatures, petition.goal);

  return (
    <>
      <p className="text-[13px] font-medium text-muted">{organisation}</p>
      <h1 className="mt-1 text-[28px] leading-[34px] font-medium tracking-[-0.03em] text-balance">{title}</h1>
      {petition.addressed_to && <p className="mt-2 text-[15px] leading-[22px] text-muted">{t("to", { to: petition.addressed_to })}</p>}
      {petition.signatures !== null && (
        <div className="mt-4">
          <p className="text-[15px] leading-[22px] font-medium">
            {petition.goal === null
              ? t("signed", { count: petition.signatures, signed: format.number(petition.signatures) })
              : t("signedOfGoal", { count: petition.signatures, signed: format.number(petition.signatures), goal: format.number(petition.goal) })}
          </p>
          {percent !== null && (
            <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-panel" role="presentation">
              <div className="h-full rounded-full bg-ink" style={{ width: `${percent}%` }} />
            </div>
          )}
        </div>
      )}
      {paragraphs(statement).map((p, i) => (
        <p key={i} className="mt-3 text-[15px] leading-[22px] whitespace-pre-line text-ink/85">
          {p}
        </p>
      ))}
      {petition.closes_at && (
        <p className="mt-3 text-[13px] text-muted">{t("closes", { date: format.dateTime(new Date(petition.closes_at), { dateStyle: "long", timeStyle: "short" }) })}</p>
      )}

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
            {(a) => <input {...input(a)} name="first_name" autoComplete="given-name" required maxLength={NAME_MAX} />}
          </Row>
          <Row label={t("lastName")} error={error("last_name")}>
            {(a) => <input {...input(a)} name="last_name" autoComplete="family-name" required maxLength={NAME_MAX} />}
          </Row>
        </div>
        <Row label={t("email")} error={error("email")}>
          {(a) => <input {...input(a)} name="email" type="email" autoComplete="email" required maxLength={254} />}
        </Row>
        {petition.ask_postal_code && (
          <Row label={t("postalCode")} error={error("postal_code")}>
            {(a) => <input {...input(a)} name="postal_code" autoComplete="postal-code" required maxLength={POSTAL_CODE_MAX + 2} className={`${inputStyle} uppercase`} />}
          </Row>
        )}
        {petition.ask_comment && (
          <Row label={t("comment")} optional={t("optional")} error={error("comment")}>
            {(a) => <textarea {...input(a)} name="comment" rows={3} maxLength={COMMENT_MAX} className={`${inputStyle} h-auto py-2.5`} />}
          </Row>
        )}

        <label className="flex items-start gap-2.5 text-[13px] leading-5 text-muted">
          <input type="checkbox" name="keep_informed" className="mt-0.5 size-4 shrink-0 accent-ink" />
          {t("keepInformed", { organisation })}
        </label>

        {general && (
          <p role="alert" className="rounded-[10px] bg-bad/[0.06] px-3.5 py-2.5 text-[13px] text-bad">
            {general}
          </p>
        )}

        <button type="submit" disabled={send.status === "sending"} className={`mt-1 ${buttonStyle}`}>
          {send.status === "sending" ? t("sending") : t("submit")}
        </button>
        <p className="text-[12.5px] leading-[18px] text-muted">{t(petition.ask_comment ? "privacyComment" : "privacy", { organisation })}</p>
      </form>
    </>
  );
}
