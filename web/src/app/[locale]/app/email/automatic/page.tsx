import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { AutomaticMessageCard } from "@/components/email/automatic-messages";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { automaticKinds } from "@/lib/email/automatic";
import { loadFields, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { saveAutomatic } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.email.automatic");
  return { title: `${t("title")} — Writ` };
}

// The automatic messages' switches (decision 0051), for owners and admins.
export default async function AutomaticMessagesPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.email.automatic");
  if (!can(ws.current.role, "mail_settings.manage")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        <PageTitle title={t("title")} description={t("intro")} />
        <NoAccess title={tx("title")} body={tx("body")} />
      </div>
    );
  }
  const [got, fields] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/automatic-messages", { params: { path: { tenant_id: ws.current.id } } })),
    loadFields(ctx),
  ]);
  const list = orProblem(got, ctx);
  const dateFields = fields.filter((f) => f.kind === "date").map((f) => ({ id: f.id, label: f.label }));

  return (
    <div>
      <PageTitle title={t("title")} description={t("intro")} />
      <p className="mt-2 text-[13.5px]">
        <Link href="/app/email" className="font-medium underline underline-offset-2">
          {t("back")}
        </Link>
      </p>
      <div className="mt-6 flex max-w-4xl flex-col gap-6">
        {list ? (
          automaticKinds.map((kind) => {
            const message = list.data.find((m) => m.kind === kind);
            return message ? (
              <Card key={kind}>
                <AutomaticMessageCard message={message} dateFields={dateFields} save={saveAutomatic} />
              </Card>
            ) : null;
          })
        ) : (
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        )}
      </div>
    </div>
  );
}
