import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { RefreshWhile } from "@/components/app/refresh-while";
import { NoAccess } from "@/components/app/states";
import { ImportSteps } from "@/components/imports/import-steps";
import { PageTitle } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { isWorking } from "@/lib/imports/mapping";
import { loadFields, loadTags, orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { checkImport, commitImport, undoImport } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.imports");
  return { title: `${t("title")} — Writ` };
}

// One import, at whatever step it has reached: matching columns, the
// check and preview, importing, done (with undo), or ended.
export default async function ImportPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.imports");
  if (!can(ws.current.role, "import.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/imports/{import_id}", { params: { path: { tenant_id: ws.current.id, import_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const imp = orProblem(got, ctx);
  if (!imp) throw new Error("import: could not be loaded");
  const [fields, tags] = await Promise.all([loadFields(ctx), loadTags(ctx)]);

  return (
    <div>
      <Link href="/app/contacts/import" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("allImports")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("title")} description={t("rowCount", { count: imp.row_count })} />
      </div>
      <RefreshWhile active={isWorking(imp.status)} />
      <ImportSteps imp={imp} fields={fields} tags={tags} check={checkImport} commit={commitImport} undo={undoImport} />
    </div>
  );
}
