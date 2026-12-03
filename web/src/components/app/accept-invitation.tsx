"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useEffect, useState, useSyncExternalStore, useTransition } from "react";

import { primaryButton, secondaryButton } from "@/components/auth/styles";
import type { InvitationSummary } from "@/app/[locale]/invite/actions";
import { errorText } from "@/lib/actions/errors";
import type { ActionResult } from "@/lib/actions/result";
import { tokenFromHash } from "@/lib/workspace/team";

import { Button } from "./button";

/** Where the token waits, for this tab only, while the invitee signs in. */
const STORAGE_KEY = "writ-invitation";

type Checked = { token: string; result: ActionResult<InvitationSummary> };

const noSubscription = () => () => {};

/** The token this page load took from a fragment, in case storage is refused. */
let taken: string | null = null;

/** Reads the token from the link's fragment (then removes it from the address bar) or from this tab's storage. */
function takeToken(): string | null {
  const fromHash = tokenFromHash(window.location.hash);
  if (fromHash) {
    taken = fromHash;
    try {
      sessionStorage.setItem(STORAGE_KEY, fromHash);
    } catch {
      // Storage refused (private mode): the token still works for this page.
    }
    history.replaceState(null, "", window.location.pathname + window.location.search);
    return fromHash;
  }
  if (taken) return taken;
  try {
    return tokenFromHash(sessionStorage.getItem(STORAGE_KEY) ?? "");
  } catch {
    return null;
  }
}

function forgetToken() {
  taken = null;
  try {
    sessionStorage.removeItem(STORAGE_KEY);
  } catch {
    // Nothing kept.
  }
}

export function AcceptInvitation({
  signedIn,
  email,
  signInHref,
  signUpHref,
  preview,
  accept,
}: {
  signedIn: boolean;
  /** The signed-in user's verified address, if the provider gave one. */
  email: string | null;
  signInHref: string;
  signUpHref: string;
  preview: (locale: string, token: string) => Promise<ActionResult<InvitationSummary>>;
  accept: (locale: string, token: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.invite");
  const tk = useTranslations("App.kinds");
  const tr = useTranslations("App.roles");
  const te = useTranslations("App.errors");
  const format = useFormatter();
  const locale = useLocale();
  // The token is read in the browser only: undefined while rendering on
  // the server, then the token or null. Reading it is idempotent (the
  // fragment moves to this tab's storage), so it is safe as a snapshot.
  const token = useSyncExternalStore(noSubscription, takeToken, () => undefined);
  const [checked, setChecked] = useState<Checked | null>(null);
  const [accepting, startAccept] = useTransition();
  const [acceptError, setAcceptError] = useState<string | null>(null);

  useEffect(() => {
    if (!token || !signedIn) return;
    let live = true;
    preview(locale, token)
      .then((result) => live && setChecked({ token, result }))
      .catch(() => live && setChecked({ token, result: { ok: false, error: "unavailable" } }));
    return () => {
      live = false;
    };
  }, [token, signedIn, locale, preview]);

  if (token === undefined || (token && signedIn && checked?.token !== token)) {
    return (
      <p role="status" className="text-[14px] text-muted">
        {t("checking")}
      </p>
    );
  }

  if (token === null) return <Note title={t("noTokenTitle")} body={t("noTokenBody")} />;

  if (!signedIn) {
    return (
      <div className="flex flex-col gap-4">
        <p className="text-[14px] leading-[1.6] text-muted">{t("signInFirst")}</p>
        <a href={signInHref} className={primaryButton}>
          {t("signIn")}
        </a>
        <a href={signUpHref} className={secondaryButton}>
          {t("signUp")}
        </a>
      </div>
    );
  }

  const result = checked!.result;
  if (!result.ok) {
    // Not found covers a wrong address, an expired or used link, and a revoked one: the API does not say which.
    const notFound = result.error === "not_found";
    return (
      <Note
        title={notFound ? t("notFoundTitle") : t("problemTitle")}
        body={notFound ? (email ? t("notFoundBodyWithEmail", { email }) : t("notFoundBody")) : errorText(te, result.error)}
      />
    );
  }

  const invitation = result.data;
  const go = () =>
    startAccept(async () => {
      setAcceptError(null);
      try {
        const result = await accept(locale, token);
        // On success the action redirects into the workspace.
        if (!result.ok) setAcceptError(result.error === "not_found" ? t("notFoundBody") : errorText(te, result.error));
        else forgetToken();
      } catch (e) {
        forgetToken();
        throw e;
      }
    });
  return (
    <div className="flex flex-col gap-5">
      <div className="rounded-2xl bg-panel px-5 py-4 ring-1 ring-line">
        <p className="text-[16px] font-semibold tracking-[-0.01em]">{invitation.workspace}</p>
        <p className="mt-1 text-[13.5px] text-muted">
          {t("offer", { kind: tk(invitation.kind), role: tr(invitation.role) })}
        </p>
        <p className="mt-1 text-[12.5px] text-muted">{t("expires", { date: format.dateTime(new Date(invitation.expiresAt), { dateStyle: "medium" }) })}</p>
      </div>
      {email && <p className="text-[13px] text-muted">{t("joiningAs", { email })}</p>}
      {acceptError && (
        <p role="alert" className="text-[13.5px] text-bad">
          {acceptError}
        </p>
      )}
      <Button variant="primary" className="h-11 text-[14.5px]" pending={accepting} onClick={go}>
        {t("accept")}
      </Button>
    </div>
  );
}

function Note({ title, body }: { title: string; body: string }) {
  return (
    <div role="status">
      <p className="text-[15px] font-semibold">{title}</p>
      <p className="mt-1.5 text-[14px] leading-[1.6] text-muted">{body}</p>
    </div>
  );
}
