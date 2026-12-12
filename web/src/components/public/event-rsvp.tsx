"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { type FormEvent, useEffect, useState } from "react";

import { inputStyle } from "@/components/auth/fields";
import { eventDescription, eventTimes, eventTitle, type PublicEvent } from "@/lib/events/events";
import { fieldProblems, paragraphs, type Problem, publicApi, type SignupField } from "@/lib/public-api";

import { buttonStyle, Notice, PublicPage } from "./public-page";
import { Row } from "./row";

// `started` is worked out when the event is read: its page takes no
// answers once the event has begun, though it shows the event until it is
// over.
type Load = { status: "loading" } | { status: "missing" } | { status: "failed" } | { status: "ready"; event: PublicEvent; started: boolean };

type Send =
  | { status: "idle" }
  | { status: "sending" }
  | { status: "invalid"; problems: Partial<Record<SignupField, Problem>> }
  | { status: "started" | "closed" | "busy" | "unavailable" | "failed" }
  | { status: "done"; email: string };

// An event's public page, at /{locale}/events/{key} (decision 0071), and
// the same page inside another website's frame at .../embed. The browser
// reads the event and sends the answer itself; it counts once the person
// follows the link emailed to them, as going if a place is left then, or
// on the waitlist. The online link is never shown here: it is in the
// emails of those going.
export function EventRsvp({ eventKey, embed = false }: { eventKey: string; embed?: boolean }) {
  const t = useTranslations("EventRsvp");
  const [api] = useState(publicApi);
  const [load, setLoad] = useState<Load>({ status: "loading" });

  useEffect(() => {
    if (!api) return;
    let live = true;
    api
      .GET("/v1/event", { params: { query: { key: eventKey } } })
      .then(({ data, response }) => {
        if (!live) return;
        if (data)
          setLoad({
            status: "ready",
            event: data,
            started: Date.parse(data.starts_at) <= Date.now(),
          });
        else setLoad({ status: response.status === 404 ? "missing" : "failed" });
      })
      .catch(() => live && setLoad({ status: "failed" }));
    return () => {
      live = false;
    };
  }, [api, eventKey]);

  const shown: Load = api ? load : { status: "failed" };
  const localeHref = embed ? undefined : `/events/${eventKey}`;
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
        <PublicPage localeHref={localeHref} organisation={shown.event.organisation} embed={embed}>
          <Filled event={shown.event} started={shown.started} />
        </PublicPage>
      );
  }
}

function Filled({ event, started }: { event: PublicEvent; started: boolean }) {
  const t = useTranslations("EventRsvp");
  const format = useFormatter();
  const locale = useLocale() === "fr" ? "fr" : "en";
  const organisation = event.organisation.name;
  const title = eventTitle(event, locale);
  const description = eventDescription(event, locale);
  const [send, setSend] = useState<Send>({ status: "idle" });

  if (send.status === "done") {
    return <Notice done title={t("done.title")} body={t("done.body", { email: send.email, title })} />;
  }

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const api = publicApi();
    if (!api) return setSend({ status: "failed" });
    const data = new FormData(e.currentTarget);
    const text = (name: string) => String(data.get(name) ?? "").trim();
    const email = text("email");
    setSend({ status: "sending" });
    try {
      const { error, response } = await api.POST("/v1/event/rsvp", {
        params: { query: { key: event.key } },
        body: {
          first_name: text("first_name"),
          last_name: text("last_name") || undefined,
          email,
          language: locale,
          keep_informed: data.get("keep_informed") === "on",
          website: text("website") || undefined,
        },
      });
      if (response.status === 202) setSend({ status: "done", email });
      else if (response.status === 422) setSend({ status: "invalid", problems: fieldProblems(error) });
      else if (response.status === 409) setSend({ status: "started" });
      else if (response.status === 404) setSend({ status: "closed" });
      else if (response.status === 429) setSend({ status: "busy" });
      else if (response.status === 503) setSend({ status: "unavailable" });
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
    return field === "email" ? t("errors.email") : t("errors.invalid");
  };
  const input = (a: { id: string; describedBy?: string; invalid: boolean }) => ({
    id: a.id,
    "aria-invalid": a.invalid || undefined,
    "aria-describedby": a.describedBy,
    className: inputStyle,
  });
  const general =
    send.status === "started" || send.status === "closed" || send.status === "busy" || send.status === "unavailable" || send.status === "failed"
      ? t(`errors.${send.status}`)
      : send.status === "invalid" && Object.keys(problems).length === 0
        ? t("errors.failed")
        : undefined;
  const full = event.places_left === 0;
  const where = [event.place, event.online && t("online")].filter(Boolean).join(" · ");

  return (
    <>
      <p className="text-[13px] font-medium text-muted">{organisation}</p>
      <h1 className="mt-1 text-[28px] leading-[34px] font-medium tracking-[-0.03em] text-balance">{title}</h1>
      <dl className="mt-4 grid gap-1 text-[15px] leading-[22px]">
        <dt className="sr-only">{t("when")}</dt>
        <dd>{eventTimes(format, event, event.time_zone)}</dd>
        {where && (
          <>
            <dt className="sr-only">{t("where")}</dt>
            <dd>{where}</dd>
          </>
        )}
        {event.places_left !== null && !event.cancelled && (
          <>
            <dt className="sr-only">{t("placesLeftLabel")}</dt>
            <dd className="text-muted">{t("placesLeft", { count: event.places_left })}</dd>
          </>
        )}
      </dl>
      {paragraphs(description).map((p, i) => (
        <p key={i} className="mt-3 text-[15px] leading-[22px] whitespace-pre-line text-muted">
          {p}
        </p>
      ))}

      {event.cancelled || started ? (
        <p role="status" className="mt-7 rounded-[10px] bg-panel px-3.5 py-2.5 text-[14px] text-ink/80">
          {t(event.cancelled ? "cancelled" : "started")}
        </p>
      ) : (
        <form onSubmit={submit} className="mt-7 grid gap-4">
          {/* Hidden from people; programs that fill in forms fill it in. */}
          <div aria-hidden="true" className="absolute -left-[9999px] h-px w-px overflow-hidden">
            <label>
              Website
              <input type="text" name="website" tabIndex={-1} autoComplete="off" />
            </label>
          </div>

          {full && <p className="rounded-[10px] bg-panel px-3.5 py-2.5 text-[14px] text-ink/80">{t("full")}</p>}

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
            {send.status === "sending" ? t("sending") : t(full ? "submitWaitlist" : "submit")}
          </button>
          <p className="text-[12.5px] leading-[18px] text-muted">{t("privacy", { organisation })}</p>
        </form>
      )}
    </>
  );
}
