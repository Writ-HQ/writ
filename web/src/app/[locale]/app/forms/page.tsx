import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { FormsView } from "@/components/forms/forms-view";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { cursorFrom } from "@/lib/forms/forms";
import { loadMailReady } from "@/lib/forms/server";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { LIST_PAGE } from "@/lib/paging";

type Props = { params: Promise<{ locale: string }>; searchParams: Promise<Record<string, string | string[] | undefined>> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  return { title: `${t("forms")} | Writ` };
}

// The workspace's signup forms (decision 0023): public pages where people
// ask to get its email, and confirm by a link before they are added.
export default async function FormsPage({ params, searchParams }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const tn = await getTranslations("Dashboard");
  const t = await getTranslations("App.forms");
  const manage = can(role, "form.manage");
  const newForm = (
    <Link href="/app/forms/new" className={buttonStyles({ variant: "primary" })}>
      {t("new")}
    </Link>
  );
  const title = <PageTitle title={tn("nav.forms")} description={tn("about.forms")} action={manage ? newForm : undefined} />;
  if (!can(role, "form.read")) {
    const tx = await getTranslations("App.noAccess");
    return (
      <div>
        {title}
        <div className="mt-6">
          <NoAccess title={tx("title")} body={tx("body")} />
        </div>
      </div>
    );
  }

  const cursor = cursorFrom((await searchParams).after);
  const [got, mail] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/signup-forms", { params: { path: { tenant_id: ws.current.id }, query: { limit: LIST_PAGE, ...(cursor ? { cursor } : {}) } } })),
    manage ? loadMailReady(ctx) : Promise.resolve(null),
  ]);
  const page = orProblem(got, ctx);

  return (
    <div>
      {title}
      {manage && mail && !mail.configured && (
        <p role="note" className="mt-6 rounded-xl bg-warning/10 px-4 py-3 text-[15px] leading-[1.55] text-ink/80">
          {t("needsMail")}
        </p>
      )}
      {!page ? (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      ) : page.data.length === 0 && !cursor ? (
        <EmptyState className="mt-6" title={t("emptyTitle")} body={manage ? t("emptyBody") : t("emptyBodyStaff")} action={manage ? newForm : undefined} />
      ) : (
        <FormsView forms={page.data} nextCursor={page.page.next_cursor ?? null} />
      )}
    </div>
  );
}
