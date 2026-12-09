import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { DeleteForm, OpenClose } from "@/components/forms/form-controls";
import { FormEditor } from "@/components/forms/form-editor";
import { FormLinks } from "@/components/forms/form-link";
import { FormPicture } from "@/components/forms/form-picture";
import { FormStatusBadge } from "@/components/forms/status";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { formToValues, tagNames, type SignupForm } from "@/lib/forms/forms";
import { consentWords, loadMailReady } from "@/lib/forms/server";
import { loadTags, orProblem } from "@/lib/people/server";
import { paragraphs } from "@/lib/public-api";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { deleteForm, removeFormPicture, setFormPicture, updateForm } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.forms.form");
  return { title: `${t("metaTitle")} — Writ` };
}

// One signup form: its links to share, its counts, and (for owners and
// admins) its text, tags and whether it is open.
export default async function FormPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.forms.form");
  if (!can(role, "form.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/signup-forms/{form_id}", { params: { path: { tenant_id: ws.current.id, form_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const form = orProblem(got, ctx);
  if (!form) throw new Error("form: could not be loaded");

  const manage = can(role, "form.manage");
  const [tags, mail] = await Promise.all([loadTags(ctx), manage ? loadMailReady(ctx) : Promise.resolve(null)]);
  const mailReady = mail?.configured ?? true;

  return (
    <div>
      <Link href="/app/forms" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-start gap-4">
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-2 text-[13px] text-muted">
            <FormStatusBadge status={form.status} />
          </p>
          <h1 className="mt-1 text-[24px] font-semibold tracking-[-0.02em]">{form.name}</h1>
          <p className="mt-1 max-w-2xl text-[13.5px] text-muted">{form.status === "open" ? t("openNote") : t("closedNote")}</p>
        </div>
        {manage && (
          <div className="flex gap-2">
            <OpenClose formId={form.id} status={form.status} mailReady={mailReady} update={updateForm} />
            <DeleteForm formId={form.id} name={form.name} remove={deleteForm} />
          </div>
        )}
      </div>
      {manage && !mailReady && form.status === "closed" && (
        <p role="note" className="mt-4 max-w-3xl rounded-xl bg-warning/10 px-4 py-3 text-[13.5px] leading-[1.55] text-ink/80">
          {t("needsMail")}
        </p>
      )}

      <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1fr)_18rem]">
        <Card title={t("linkTitle")} hint={t("linkHint")}>
          <FormLinks formKey={form.key} titles={{ en: form.en.title, fr: form.fr.title }} />
        </Card>
        <Card title={t("countsTitle")}>
          <dl className="grid grid-cols-2 gap-4">
            <div>
              <dt className="text-[12.5px] text-muted">{t("confirmed")}</dt>
              <dd className="mt-0.5 text-[24px] font-semibold tabular-nums">{form.stats.confirmed}</dd>
            </div>
            <div>
              <dt className="text-[12.5px] text-muted">{t("pending")}</dt>
              <dd className="mt-0.5 text-[24px] font-semibold tabular-nums">{form.stats.pending}</dd>
            </div>
          </dl>
          <p className="mt-3 text-[12.5px] leading-[1.5] text-muted">{t("countsHint")}</p>
        </Card>
      </div>

      {manage && (
        <div className="mt-5 max-w-3xl">
          <FormPicture formId={form.id} formKey={form.key} open={form.status === "open"} picture={form.picture} set={setFormPicture} remove={removeFormPicture} />
        </div>
      )}

      <div className="mt-5">
        {manage ? (
          <FormEditor
            key={form.updated_at}
            formId={form.id}
            initial={formToValues(form)}
            tags={tags}
            mailReady={mailReady}
            consent={await consentWords(mail?.fromName || ws.current.name)}
            update={updateForm}
          />
        ) : (
          <ReadOnly form={form} tags={tagNames(form.tag_ids, tags)} />
        )}
      </div>
    </div>
  );
}

/** What staff see of a form (form.read): its text and what it gives people. */
async function ReadOnly({ form, tags }: { form: SignupForm; tags: string[] }) {
  const t = await getTranslations("App.forms.form");
  return (
    <div className="flex max-w-3xl flex-col gap-5">
      {(["en", "fr"] as const).map((lang) => (
        <Card key={lang} title={t(`text.${lang}`)}>
          <div lang={lang}>
            <p className="text-[15px] font-medium">{form[lang].title}</p>
            {paragraphs(form[lang].intro).map((p, i) => (
              <p key={i} className="mt-2 text-[13.5px] leading-[1.55] whitespace-pre-line text-muted">
                {p}
              </p>
            ))}
          </div>
        </Card>
      ))}
      <Card title={t("givesTitle")}>
        <p className="text-[13.5px]">{form.ask_phone ? t("asksPhone") : t("noPhone")}</p>
        <p className="mt-2 text-[13.5px]">{tags.length ? t("tags", { tags: tags.join(", ") }) : t("noTags")}</p>
      </Card>
    </div>
  );
}
