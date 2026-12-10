import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { MailingEditor } from "@/components/email/mailing-editor";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { emptyMailing } from "@/lib/email/email";
import { loadMailSettings } from "@/lib/email/server";
import { loadLists } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { countAudience, createMailing, deleteMailing, saveAsTemplate, scheduleMailing, sendMailing, testMailing, unscheduleMailing, updateMailing } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.email.form");
  return { title: `${t("newTitle")} — Writ` };
}

// Writing a new mailing. It is saved as a draft; testing and sending
// happen on its own page.
export default async function NewMailingPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.email");
  if (!can(ws.current.role, "mailing.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [lists, settings] = await Promise.all([loadLists({ ...ws, locale }), loadMailSettings({ ...ws, locale })]);

  return (
    <div>
      <Link href="/app/email" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("form.newTitle")} description={t("form.newDescription")} />
        <p className="mt-2 text-[13.5px]">
          <Link href="/app/email/templates" className="font-medium underline underline-offset-2 hover:text-ink">
            {t("templates.startFrom")}
          </Link>
        </p>
      </div>
      <div className="mt-6 max-w-3xl">
        <MailingEditor
          mailingId={null}
          initial={emptyMailing}
          lists={lists}
          canSend={false}
          configured={false}
          clicksCounted={settings?.clicks_counted ?? false}
          scheduling={{ timeZone: ws.current.timeZone, zoneLabel: "", at: null, failure: null, refusal: null }}
          actions={{ create: createMailing, update: updateMailing, test: testMailing, send: sendMailing, remove: deleteMailing, count: countAudience, schedule: scheduleMailing, unschedule: unscheduleMailing, saveAsTemplate }}
        />
      </div>
    </div>
  );
}
