import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { MembershipActions } from "@/components/memberships/membership-actions";
import { StatusPill } from "@/components/memberships/memberships-table";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { canAskPayment, canRenew, typeName } from "@/lib/memberships/memberships";
import { hasMemberships, loadTypes } from "@/lib/memberships/server";
import { formatCents } from "@/lib/payments/payments";
import { loadPaymentAccount, takesPayments } from "@/lib/payments/server";
import { orProblem } from "@/lib/people/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { askMembershipPayment, cancelMembership, deleteMembership, renewMembership } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  // The member's name stays out of the title: titles end up in history and tab lists.
  const t = await getTranslations("App.memberships");
  return { title: `${t("metaTitle")} — Writ` };
}

// One membership: whose, of which type, where it stands, and every term
// with how it was paid; and renewing, asking for a payment, cancelling or
// deleting it.
export default async function MembershipPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasMemberships(ws)) notFound();
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.memberships");
  if (!can(role, "membership.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/memberships/{membership_id}", { params: { path: { tenant_id: ws.current.id, membership_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const m = orProblem(got, ctx);
  if (!m) throw new Error("membership: could not be loaded");
  const [types, account] = await Promise.all([loadTypes(ctx), takesPayments(ws) && can(role, "payment.request") ? loadPaymentAccount(ctx) : null]);
  const type = types?.find((y) => y.id === m.type_id);
  const format = await getFormatter();
  const day = (d: string) => format.dateTime(new Date(`${d}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
  const when = (at: string) => format.dateTime(new Date(at), { dateStyle: "medium", timeZone: ws.current.timeZone });
  const person = [m.person.first_name, m.person.last_name].filter(Boolean).join(" ") || t("table.unnamed");
  const write = can(role, "membership.write");

  return (
    <div>
      <Link href="/app/memberships" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-[26px] font-semibold tracking-[-0.02em]">{type ? typeName(type, locale) : t("membership")}</h1>
          <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[14px] text-muted">
            <StatusPill status={m.status} />
            {m.person.deleted ? (
              <span>{t("table.deletedPerson")}</span>
            ) : (
              <Link href={`/app/contacts/${m.person.id}`} className="font-medium text-ink underline-offset-2 hover:underline">
                {person}
              </Link>
            )}
          </p>
        </div>
        <MembershipActions
          membershipId={m.id}
          can={{
            renew: write && canRenew(m),
            askPayment: write && account?.status === "active" && !!type && canAskPayment(m, type),
            cancel: write && m.status !== "cancelled",
            remove: can(role, "membership.manage"),
          }}
          actions={{ renew: renewMembership, cancel: cancelMembership, remove: deleteMembership, askPayment: askMembershipPayment }}
        />
      </div>

      {m.monthly_payments && (
        <p className={`mt-5 max-w-3xl rounded-xl p-4 text-[13.5px] leading-[1.55] ${m.status === "cancelled" ? "bg-bad/10 text-bad" : "bg-panel"}`}>
          {m.status === "cancelled" ? t("monthly.cancelled") : t("monthly.active")}
        </p>
      )}

      <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]">
        <Card title={t("details")}>
          <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] gap-x-4 gap-y-2 text-[13.5px]">
            <dt className="text-muted">{t("joined")}</dt>
            <dd>{m.joined_on ? day(m.joined_on) : t("notYet")}</dd>
            <dt className="text-muted">{t("ends")}</dt>
            <dd>{m.ends_on ? day(m.ends_on) : m.joined_on ? t("table.forLife") : t("notYet")}</dd>
            {type && (
              <>
                <dt className="text-muted">{t("term")}</dt>
                <dd>{type.term_months === null ? t("terms.life") : t("terms.months", { count: type.term_months })}</dd>
                <dt className="text-muted">{t("price")}</dt>
                <dd>{type.price_cents === null ? t("free") : formatCents(type.price_cents, locale)}</dd>
              </>
            )}
            {m.cancelled_at && (
              <>
                <dt className="text-muted">{t("cancelledOn")}</dt>
                <dd>
                  {when(m.cancelled_at)}
                  {m.cancelled_by && <span className="block text-[12.5px] text-muted">{t("by", { name: m.cancelled_by.display_name || t("formerMember") })}</span>}
                </dd>
              </>
            )}
          </dl>
        </Card>
        <Card title={t("termsTitle")} hint={t("termsHint")}>
          {m.terms.length === 0 ? (
            <p className="text-[13.5px] text-muted">{t("noTerms")}</p>
          ) : (
            <ul role="list" className="flex flex-col divide-y divide-line text-[13.5px]">
              {m.terms.map((term) => (
                <li key={term.id} className="flex flex-wrap gap-x-4 gap-y-1 py-2.5 first:pt-0 last:pb-0">
                  <span className="min-w-0 flex-1">
                    <span className="font-medium">
                      {term.ends_on ? t("termDays", { from: day(term.starts_on), to: day(term.ends_on) }) : t("termForLife", { from: day(term.starts_on) })}
                    </span>
                    <span className="block text-[12.5px] text-muted">
                      {[
                        t(`paidBy.${term.paid_by}`),
                        term.amount_cents !== null && formatCents(term.amount_cents, locale),
                        term.recorded_by ? t("recordedBy", { name: term.recorded_by.display_name || t("formerMember"), date: when(term.created_at) }) : t("recordedOn", { date: when(term.created_at) }),
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                    {term.note && <span className="mt-1 block whitespace-pre-line text-ink/80">{term.note}</span>}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}
