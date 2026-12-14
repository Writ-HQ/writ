import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { TemplateEditor } from "@/components/email/template-editor";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { templateToForm } from "@/lib/email/templates";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { createTemplate, deleteTemplate, startFromTemplate, updateTemplate } from "../../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The template's name stays out of the title, as a mailing's does.
  const t = await getTranslations("App.email.templates");
  return { title: `${t("metaTitle")} | Writ` };
}

// One template, edited here, and started from.
export default async function TemplatePage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.email.templates");
  if (!can(ws.current.role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/mail-templates/{template_id}", { params: { path: { tenant_id: ws.current.id, template_id: id } } }),
  );
  if (!got.ok && got.status === 404) notFound();
  const template = orProblem(got, { ...ws, locale });
  if (!template) throw new Error("template: could not be loaded");

  return (
    <div>
      <Link href="/app/email/templates" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <h1 className="mt-3 text-[24px] font-semibold tracking-[-0.02em]">{template.name}</h1>
      <div className="mt-8">
        <TemplateEditor
          templateId={template.id}
          initial={templateToForm(template)}
          actions={{ create: createTemplate, update: updateTemplate, remove: deleteTemplate, start: startFromTemplate }}
        />
      </div>
    </div>
  );
}
