import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { DeleteOrganisation } from "@/components/organisations/delete-organisation";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { allPages } from "@/lib/api/pages";
import { websiteHref } from "@/lib/organisations/organisations";
import { displayPhone, fullName } from "@/lib/people/people";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { deleteOrganisation } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The organisation's name stays out of the title, as a person's does.
  const t = await getTranslations("App.organisations");
  return { title: `${t("metaTitle")} — Writ` };
}

// One organisation: how to reach it, notes, and the people linked to it
// with their role there. People are linked from their own page.
export default async function OrganisationPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.organisations");
  if (!can(role, "person.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const path = { tenant_id: ws.current.id, organisation_id: id };
  const [got, people] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/organisations/{organisation_id}", { params: { path } })),
    allPages((query) => callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/organisations/{organisation_id}/people", { params: { path, query } }))),
  ]);
  if (!got.ok && got.status === 404) notFound();
  const org = orProblem(got, ctx);
  if (!org) throw new Error("organisation: could not be loaded");
  const href = websiteHref(org.website);

  return (
    <div>
      <Link href="/app/contacts/organisations" className="text-[13px] text-muted hover:text-ink">
        ← {t("backToAll")}
      </Link>
      <div className="mt-3 flex flex-wrap items-center gap-4">
        <h1 className="min-w-0 flex-1 truncate text-[26px] font-semibold tracking-[-0.02em]">{org.name}</h1>
        <div className="flex gap-2">
          {can(role, "person.write") && (
            <Link href={`/app/contacts/organisations/${id}/edit`} className={buttonStyles({})}>
              {t("edit")}
            </Link>
          )}
          {can(role, "person.delete") && <DeleteOrganisation organisationId={id} people={people.ok ? people.data.length : 0} remove={deleteOrganisation} />}
        </div>
      </div>

      <div className="mt-8 grid gap-5 lg:grid-cols-2">
        <Card title={t("details")}>
          {!org.email && !org.phone && !href && !org.notes ? (
            <p className="text-[13.5px] text-muted">{t("noDetails")}</p>
          ) : (
            <div className="flex flex-col gap-2 text-[13.5px]">
              {org.email && (
                <a href={`mailto:${org.email}`} className="truncate underline-offset-2 hover:underline">
                  {org.email}
                </a>
              )}
              {org.phone && (
                <a href={`tel:${org.phone}`} className="underline-offset-2 hover:underline">
                  {displayPhone(org.phone)}
                </a>
              )}
              {href && (
                <a href={href} target="_blank" rel="noopener noreferrer nofollow" className="truncate underline-offset-2 hover:underline">
                  {org.website}
                </a>
              )}
              {org.notes && <p className="mt-2 whitespace-pre-line text-ink/80">{org.notes}</p>}
            </div>
          )}
        </Card>
        <Card title={t("people")}>
          {!people.ok ? (
            <p className="text-[13.5px] text-muted">{t("peopleError")}</p>
          ) : people.data.length === 0 ? (
            <p className="text-[13.5px] text-muted">{t("noPeople")}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-line text-[13.5px]">
              {people.data.map((p) => (
                <li key={p.link_id} className="flex items-baseline gap-3 py-2 first:pt-0 last:pb-0">
                  <Link href={`/app/contacts/${p.person.id}`} className="min-w-0 flex-1 truncate underline-offset-2 hover:underline">
                    {fullName(p.person) ?? t("unnamed")}
                  </Link>
                  {p.role && <span className="text-[12.5px] text-muted">{p.role}</span>}
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}
