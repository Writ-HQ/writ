import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { FinishConnect } from "@/components/inbox/finish-connect";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { readMetaReturn } from "@/lib/inbox/inbox";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { finishConnect } from "../actions";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.inbox.connect");
  return { title: `${t("title")} — Writ` };
}

// Where Meta sends the person back after "Continue with Facebook" (the
// redirect URI registered with Meta). Rendering it changes nothing: the
// page sends the code to Writ once, from the browser, through an action
// that checks it against the state this browser was given.
export default async function ConnectPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.inbox.connect");
  if (!can(ws.current.role, "social.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const back = readMetaReturn(await searchParams);

  return (
    <div>
      <PageTitle title={t("title")} />
      <div className="mt-6 max-w-3xl">
        <Card>
          {back.kind === "code" ? (
            <FinishConnect code={back.code} state={back.state} finish={finishConnect} />
          ) : (
            <div className="flex flex-col gap-4 text-[14px]">
              <p>{back.kind === "cancelled" ? t("cancelled") : t("expired")}</p>
              <div>
                <Link href="/app/inbox/accounts" className={buttonStyles({ variant: "primary" })}>
                  {t("tryAgain")}
                </Link>
              </div>
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}
