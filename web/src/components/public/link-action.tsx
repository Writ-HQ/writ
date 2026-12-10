"use client";

import { useFormatter, useTranslations } from "next-intl";
import { useEffect, useState } from "react";

import { paragraphs } from "@/lib/public-api";
import { shiftTimes } from "@/lib/shifts/shifts";

import { buttonStyle, Notice, PublicPage } from "./public-page";

// What a link's page knows once the link is read: who sent it, what for,
// and whether it has been followed already; `thanks` is the organisation's
// own message, shown once it is done. A volunteer shift's link also
// carries when and where the shift is.
export type LinkInfo = {
  organisation: string;
  title?: string;
  thanks?: string;
  shift?: { starts_at: string; ends_at: string; time_zone: string; place: string };
  done: boolean;
};

type Result = { status: number; info?: LinkInfo };

type State =
  | { status: "loading" }
  | { status: "missing" | "failed" }
  | { status: "ready" | "working"; info: LinkInfo }
  | { status: "done"; info: LinkInfo; already: boolean };

type Props = {
  /** The messages namespace: SignupConfirm, ShiftConfirm or Unsubscribe. */
  namespace: "SignupConfirm" | "ShiftConfirm" | "Unsubscribe";
  /** The link's token; "" when the link has none. */
  token: string;
  /** Reads the link, changing nothing. */
  read: (token: string) => Promise<Result>;
  /** Does what the link is for. */
  act: (token: string) => Promise<Result>;
};

// The page behind a link in an email: a confirmation link or an
// unsubscribe link. Opening it only reads the link, since mail scanners
// open links too; the change happens when the person presses the button.
export function LinkAction({ namespace, token, read, act }: Props) {
  const t = useTranslations(namespace);
  const ts = useTranslations("ShiftConfirm");
  const format = useFormatter();
  const [state, setState] = useState<State>({ status: "loading" });

  useEffect(() => {
    if (!token) return;
    let live = true;
    read(token)
      .then(({ status, info }) => {
        if (!live) return;
        if (info) setState(info.done ? { status: "done", info, already: true } : { status: "ready", info });
        else setState({ status: status === 404 ? "missing" : "failed" });
      })
      .catch(() => live && setState({ status: "failed" }));
    return () => {
      live = false;
    };
  }, [token, read]);

  async function go(info: LinkInfo) {
    setState({ status: "working", info });
    try {
      const result = await act(token);
      if (result.info) setState({ status: "done", info: result.info, already: false });
      else setState({ status: result.status === 404 ? "missing" : "failed" });
    } catch {
      setState({ status: "failed" });
    }
  }

  const shown: State = token ? state : { status: "missing" };
  const shift = (info: LinkInfo) =>
    info.shift && (
      <dl className="mt-4 grid gap-1 text-[15px] leading-[22px]">
        <dt className="sr-only">{ts("when")}</dt>
        <dd>{shiftTimes(format, info.shift, info.shift.time_zone)}</dd>
        {info.shift.place && (
          <>
            <dt className="sr-only">{ts("where")}</dt>
            <dd>{info.shift.place}</dd>
          </>
        )}
      </dl>
    );
  let card;
  switch (shown.status) {
    case "loading":
      card = (
        <p role="status" className="text-[15px] text-muted">
          {t("loading")}
        </p>
      );
      break;
    case "missing":
    case "failed":
      card = <Notice title={t(`${shown.status}.title`)} body={t(`${shown.status}.body`)} />;
      break;
    case "done":
      card = (
        <>
          <Notice
            done
            title={t(shown.already ? "already.title" : "done.title")}
            body={t(shown.already ? "already.body" : "done.body", { organisation: shown.info.organisation, title: shown.info.title ?? "" })}
          />
          {shift(shown.info)}
          {paragraphs(shown.info.thanks).map((p, i) => (
            <p key={i} className="mt-3 text-[15px] leading-[22px] whitespace-pre-line text-ink">
              {p}
            </p>
          ))}
        </>
      );
      break;
    case "ready":
    case "working":
      card = (
        <>
          <p className="text-[13px] font-medium text-muted">{shown.info.organisation}</p>
          <h1 className="mt-1 text-[24px] leading-[30px] font-medium tracking-[-0.02em]">{t("title")}</h1>
          <p className="mt-2 text-[15px] leading-[22px] text-muted">
            {t("body", { organisation: shown.info.organisation, title: shown.info.title ?? "" })}
          </p>
          {shift(shown.info)}
          <button
            type="button"
            onClick={() => go(shown.info)}
            disabled={shown.status === "working"}
            className={`mt-6 ${buttonStyle}`}
          >
            {shown.status === "working" ? t("working") : t("button")}
          </button>
        </>
      );
      break;
  }
  return <PublicPage>{card}</PublicPage>;
}
