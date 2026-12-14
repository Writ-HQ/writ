import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { FormEditor } from "@/components/forms/form-editor";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { emptyForm } from "@/lib/forms/forms";
import { consentWords, loadMailReady } from "@/lib/forms/server";
import { loadTags } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createForm } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.forms.editor");
  return { title: `${t("newTitle")} | Writ` };
}

// Making a signup form. Owners and admins only (form.manage).
export default async function NewFormPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.forms.editor");
  if (!can(ws.current.role, "form.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [mail, tags] = await Promise.all([loadMailReady(ctx), loadTags(ctx)]);
  // Unknown settings leave it to the API, which refuses an open form without them.
  const mailReady = mail?.configured ?? true;

  return (
    <div>
      <Link href="/app/forms" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <div className="mt-6">
        <FormEditor formId={null} initial={emptyForm(mailReady)} tags={tags} mailReady={mailReady} consent={await consentWords(mail?.fromName || ws.current.name)} create={createForm} />
      </div>
    </div>
  );
}
