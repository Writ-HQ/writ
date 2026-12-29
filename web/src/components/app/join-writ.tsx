"use client";

import { useTranslations } from "next-intl";
import { useSyncExternalStore } from "react";

import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";
import { takeInvitation } from "@/lib/workspace/invitation";

const noSubscription = () => () => {};
const taken = () => takeInvitation();

/** What an invitation to Writ offers (decision 0105): an account, then a workspace of one's own. */
export function JoinWrit({
  signedIn,
  signInHref,
  signUpHref,
}: {
  /** The signed-in user's verified address, and whether they may create a workspace; null when signed out. */
  signedIn: { email: string | null; canCreate: boolean } | null;
  signInHref: string;
  signUpHref: string;
}) {
  const t = useTranslations("App.join");
  // Read in the browser only: undefined while rendering on the server.
  const token = useSyncExternalStore<string | null | undefined>(noSubscription, taken, () => undefined);

  if (signedIn?.canCreate) {
    return (
      <div className="flex flex-col gap-4">
        <p className="text-[14px] leading-[1.6] text-muted">{t("ready")}</p>
        <Link href="/app/new-workspace" className={primaryButton}>
          {t("setUp")}
        </Link>
      </div>
    );
  }
  if (signedIn) {
    // Mostly someone opening the email again once their workspace exists.
    return (
      <div className="flex flex-col gap-4">
        <Note title={t("cannotTitle")} body={signedIn.email ? t("cannotBodyWithEmail", { email: signedIn.email }) : t("cannotBody")} />
        <Link href="/app" className={primaryButton}>
          {t("open")}
        </Link>
      </div>
    );
  }
  if (token === null) return <Note title={t("noTokenTitle")} body={t("noTokenBody")} />;
  return (
    <div className="flex flex-col gap-4">
      <p className="text-[14px] leading-[1.6] text-muted">{t("start")}</p>
      <a href={signUpHref} className={primaryButton}>
        {t("signUp")}
      </a>
      <a href={signInHref} className={secondaryButton}>
        {t("signIn")}
      </a>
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
