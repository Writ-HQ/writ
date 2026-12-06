import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Attachments, DeleteEmail, FileEmail } from "@/components/cases/case-email";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { deleteEmail, fileEmail } from "../../actions";

type Props = { params: Promise<{ locale: string; emailId: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The subject stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.caseEmail");
  return { title: `${t("metaTitle")} — Writ` };
}

// One forwarded email: its text and attachments, and filing or deleting it.
export default async function CaseEmailDetailPage({ params }: Props) {
  const { locale, emailId } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(emailId)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.caseEmail");
  if (!can(role, "case.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/case-emails/{email_id}", { params: { path: { tenant_id: ws.current.id, email_id: emailId } } }));
  if (!got.ok && got.status === 404) notFound();
  const email = orProblem(got, ctx);
  if (!email) throw new Error("case email: could not be loaded");
  const format = await getFormatter();

  return (
    <div>
      {email.case ? (
        <Link href={`/app/casework/${email.case.id}`} className="text-[13px] text-muted hover:text-ink">
          ← {t("backToCase", { number: email.case.number })}
        </Link>
      ) : (
        <Link href="/app/casework/email" className="text-[13px] text-muted hover:text-ink">
          ← {t("title")}
        </Link>
      )}
      <div className="mt-3 flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <h1 className="text-[24px] font-semibold tracking-[-0.02em] break-words">{email.subject || t("noSubject")}</h1>
          <p className="mt-1 text-[13.5px] text-muted">
            {t("forwardedBy", { name: email.forwarded_by?.display_name || t("formerMember") })}
            {" · "}
            {format.dateTime(new Date(email.received_at), { dateStyle: "medium", timeStyle: "short", timeZone: ws.current.timeZone })}
          </p>
        </div>
        {can(role, "case.delete") && <DeleteEmail emailId={email.id} remove={deleteEmail} />}
      </div>

      <div className="mt-8 grid items-start gap-5 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        <Card title={t("text")}>
          <div className="text-[13.5px] leading-[1.6] break-words whitespace-pre-wrap">{email.text || t("noText")}</div>
        </Card>
        <div className="flex flex-col gap-5">
          <Card title={email.case ? t("filedOn", { number: email.case.number }) : t("notFiled")}>
            {email.case ? (
              <Link href={`/app/casework/${email.case.id}`} className="text-[13.5px] font-medium text-ink underline-offset-2 hover:underline">
                {t("openCase", { number: email.case.number })}
              </Link>
            ) : can(role, "case.write") ? (
              <FileEmail emailId={email.id} file={fileEmail} />
            ) : (
              <p className="text-[13.5px] text-muted">{t("waitingToBeFiled")}</p>
            )}
          </Card>
          <Card title={t("attachments")}>
            <Attachments email={email} />
          </Card>
        </div>
      </div>
    </div>
  );
}
