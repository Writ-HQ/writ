"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useRef, useState } from "react";

import { buttonStyles, Spinner } from "@/components/app/button";
import { Link } from "@/i18n/navigation";
import type { Connected } from "@/app/[locale]/app/inbox/actions";
import { errorText } from "@/lib/actions/errors";
import type { ActionResult } from "@/lib/actions/result";
import type { MetaReturn } from "@/lib/inbox/inbox";

import { PlatformMark } from "./platform";

type Finish = (locale: string, input: { code: string; state: string }) => Promise<ActionResult<Connected>>;

/**
 * Sends Writ the code Meta returned, once, and says what was connected and
 * what is already connected to another workspace. The code is taken out of
 * the address bar first, so it is not left in history.
 *
 * What Meta returned is kept from the first render: the action sets a
 * cookie, which makes Next.js render the page again from an address that
 * no longer holds the code, and that render must not replace the result
 * with "this sign-in expired".
 */
export function FinishConnect({ back, finish }: { back: MetaReturn; finish: Finish }) {
  const t = useTranslations("App.inbox.connect");
  const te = useTranslations("App.errors");
  const locale = useLocale();
  const started = useRef(false);
  const [returned] = useState(back);
  const [result, setResult] = useState<ActionResult<Connected> | null>(null);

  useEffect(() => {
    if (started.current || returned.kind !== "code") return;
    started.current = true;
    window.history.replaceState(null, "", window.location.pathname);
    finish(locale, { code: returned.code, state: returned.state })
      .then(setResult)
      .catch(() => setResult({ ok: false, error: "unavailable" }));
  }, [returned, locale, finish]);

  if (returned.kind !== "code") {
    return (
      <div className="flex flex-col gap-4 text-[15.5px]">
        <p>{returned.kind === "cancelled" ? t("cancelled") : t("expired")}</p>
        <div>
          <Link href="/app/inbox/accounts" className={buttonStyles({ variant: "primary" })}>
            {t("tryAgain")}
          </Link>
        </div>
      </div>
    );
  }

  if (!result) {
    return (
      <p role="status" className="flex items-center gap-2 text-[15.5px] text-muted">
        <Spinner />
        {t("finishing")}
      </p>
    );
  }

  if (!result.ok) {
    const words =
      result.error === "bad_input"
        ? t("expired")
        : result.error === "conflict"
          ? t("otherWorkspace")
          : result.error === "validation_failed"
            ? t("rejected")
            : result.error === "provider_not_configured"
              ? t("offBody")
              : result.error === "service_unavailable"
                ? t("metaDown")
                : errorText(te, result.error);
    return (
      <div className="flex flex-col gap-4 text-[15.5px]">
        <p role="alert" className="text-bad">
          {words}
        </p>
        <div>
          <Link href="/app/inbox/accounts" className={buttonStyles({ variant: "primary" })}>
            {t("tryAgain")}
          </Link>
        </div>
      </div>
    );
  }

  const { connected, taken } = result.data;
  return (
    <div className="flex flex-col gap-4 text-[15.5px] leading-[1.55]">
      {connected.length > 0 ? (
        <div>
          <p className="font-medium">{t("connected", { count: connected.length })}</p>
          <ul role="list" className="mt-2 flex flex-col gap-1.5">
            {connected.map((a) => (
              <li key={a.id} className="flex items-center gap-2">
                <PlatformMark platform={a.platform} className="size-4" />
                {a.name}
              </li>
            ))}
          </ul>
        </div>
      ) : (
        taken.length === 0 && <p>{t("nothingChosen")}</p>
      )}
      {taken.length > 0 && (
        <div className="rounded-xl bg-warning/10 px-3.5 py-2.5 text-warning">
          <p>{t("taken", { count: taken.length })}</p>
          <ul role="list" className="mt-1.5 flex flex-col gap-1">
            {taken.map((a) => (
              <li key={`${a.platform}/${a.external_id}`} className="flex items-center gap-2">
                <PlatformMark platform={a.platform} className="size-4" />
                {a.name}
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="flex gap-2">
        <Link href="/app/inbox" className={buttonStyles({ variant: "primary" })}>
          {t("toInbox")}
        </Link>
        <Link href="/app/inbox/accounts" className={buttonStyles()}>
          {t("toAccounts")}
        </Link>
      </div>
    </div>
  );
}
