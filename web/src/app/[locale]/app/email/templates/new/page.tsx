import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { TemplateEditor } from "@/components/email/template-editor";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { emptyTemplate } from "@/lib/email/templates";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createTemplate, deleteTemplate, startFromTemplate, updateTemplate } from "../../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.email.templates");
  return { title: `${t("newTitle")} — Writ` };
}

// Writing a new template.
export default async function NewTemplatePage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.email.templates");
  if (!can(ws.current.role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  return (
    <div>
      <Link href="/app/email/templates" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <div className="mt-6 max-w-3xl">
        <TemplateEditor
          templateId={null}
          initial={emptyTemplate}
          actions={{ create: createTemplate, update: updateTemplate, remove: deleteTemplate, start: startFromTemplate }}
        />
      </div>
    </div>
  );
}
