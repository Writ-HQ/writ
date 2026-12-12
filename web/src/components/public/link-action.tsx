"use client";

import { useTranslations } from "next-intl";
import { type ReactNode, useEffect, useState } from "react";

import { paragraphs } from "@/lib/public-api";

import { buttonStyle, Notice, PublicPage } from "./public-page";

// What a link's page knows once the link is read: who sent it, what for,
// and whether it has been followed already; `thanks` is the organisation's
// own message, shown once it is done. A page can carry more (a volunteer
// shift's link carries when and where it is) and show it with `details`.
export type LinkInfo = { organisation: string; title?: string; thanks?: string; done: boolean };

type Result<I> = { status: number; info?: I };

type State<I> =
  | { status: "loading" }
  | { status: "missing" | "failed" }
  | { status: "ready" | "working"; info: I }
  | { status: "done"; info: I; already: boolean };

type Props<I extends LinkInfo> = {
  /** The messages namespace: SignupConfirm, ShiftConfirm, PetitionConfirm, EventConfirm or Unsubscribe. */
  namespace: "SignupConfirm" | "ShiftConfirm" | "PetitionConfirm" | "EventConfirm" | "Unsubscribe";
  /** The link's token; "" when the link has none. */
  token: string;
  /** Reads the link, changing nothing. */
  read: (token: string) => Promise<Result<I>>;
  /** Does what the link is for. */
  act: (token: string) => Promise<Result<I>>;
  /** What else the page shows about the link, under its words. */
  details?: (info: I) => ReactNode;
};

// The page behind a link in an email: a confirmation link or an
// unsubscribe link. Opening it only reads the link, since mail scanners
// open links too; the change happens when the person presses the button.
export function LinkAction<I extends LinkInfo>({ namespace, token, read, act, details }: Props<I>) {
  const t = useTranslations(namespace);
  const [state, setState] = useState<State<I>>({ status: "loading" });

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

  async function go(info: I) {
    setState({ status: "working", info });
    try {
      const result = await act(token);
      if (result.info) setState({ status: "done", info: result.info, already: false });
      else setState({ status: result.status === 404 ? "missing" : "failed" });
    } catch {
      setState({ status: "failed" });
    }
  }

  const shown: State<I> = token ? state : { status: "missing" };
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
          {details?.(shown.info)}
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
          {details?.(shown.info)}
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
