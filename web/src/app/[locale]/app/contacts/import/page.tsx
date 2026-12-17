import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { UploadImport } from "@/components/imports/upload-import";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { uploadImport, uploadMailchimpImport } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.imports");
  return { title: `${t("title")} | Writ` };
}

// Importing people from a spreadsheet: a new upload, and the imports
// before it (each opens on its own step).
export default async function ImportsPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.imports");
  if (!can(ws.current.role, "import.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/imports", { params: { path: { tenant_id: ws.current.id }, query: { limit: 20 } } }));
  const imports = orProblem(got, { ...ws, locale })?.data ?? null;
  const format = await getFormatter();

  return (
    <div>
      <Link href="/app/contacts" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("description")} />
      </div>
      <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)]">
        <div className="flex flex-col gap-5">
          <Card title={t("newTitle")} hint={t("newHint")}>
            <UploadImport upload={uploadImport} campaign={ws.current.kind === "campaign"} />
          </Card>
          <Card title={t("mailchimp.title")} hint={t("mailchimp.hint")}>
            <UploadImport upload={uploadMailchimpImport} campaign={ws.current.kind === "campaign"} mailchimp />
          </Card>
        </div>
        <Card title={t("pastTitle")}>
          {imports === null ? (
            <p className="text-[15px] text-muted">{t("pastError")}</p>
          ) : imports.length === 0 ? (
            <p className="text-[15px] text-muted">{t("pastEmpty")}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-line text-[15px]">
              {imports.map((imp) => (
                <li key={imp.id} className="py-2.5 first:pt-0 last:pb-0">
                  <Link href={`/app/contacts/import/${imp.id}`} className="flex items-center gap-3 hover:text-accent-deep">
                    <span className="min-w-0 flex-1">
                      <span className="block font-medium">{format.dateTime(new Date(imp.created_at), { dateStyle: "medium", timeStyle: "short", timeZone: ws.current.timeZone })}</span>
                      <span className="block text-[14px] text-muted">
                        {imp.status === "committed" ? t("createdCount", { count: imp.created_count ?? 0 }) : t("rowCount", { count: imp.row_count })}
                        {imp.source === "mailchimp" && ` · ${t("mailchimp.source")}`}
                      </span>
                    </span>
                    <span className="text-[13.5px] text-muted">{t(`status.${imp.status}`)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}
