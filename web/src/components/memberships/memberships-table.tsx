"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { Link } from "@/i18n/navigation";
import { cn } from "@/lib/cn";
import { typeName, type Membership, type MembershipStatus, type MembershipType } from "@/lib/memberships/memberships";

/** A membership's status as a small pill: ending and lapsed stand out. */
export function StatusPill({ status }: { status: MembershipStatus }) {
  const t = useTranslations("App.memberships.status");
  const tone: Record<MembershipStatus, string> = {
    active: "bg-good/10 text-good",
    ending: "bg-accent-soft text-accent-deep",
    lapsed: "bg-bad/10 text-bad",
    pending: "bg-panel text-ink/70",
    cancelled: "bg-panel text-muted",
  };
  return <span className={cn("inline-flex h-[22px] items-center rounded-full px-2 text-[12px] font-medium whitespace-nowrap", tone[status])}>{t(status)}</span>;
}

/** A calendar day (YYYY-MM-DD) in the reader's words, never moved by a time zone. */
export function useDay() {
  const format = useFormatter();
  return (day: string) => format.dateTime(new Date(`${day}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
}

/**
 * Memberships: who, which type, where it stands and its last day. Each
 * opens its own page. On a person's page the person is left out.
 */
export function MembershipsTable({ memberships, types, showPerson = true }: { memberships: Membership[]; types: MembershipType[]; showPerson?: boolean }) {
  const t = useTranslations("App.memberships.table");
  const locale = useLocale();
  const day = useDay();
  const names = new Map(types.map((y) => [y.id, typeName(y, locale)]));
  if (memberships.length === 0) return <p className="text-[13.5px] text-muted">{t("empty")}</p>;
  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-left text-[13.5px]" aria-label={t("label")}>
        <thead className="text-[12.5px] text-muted">
          <tr className="border-b border-line">
            {showPerson && <th scope="col" className="py-2 pr-4 font-medium">{t("person")}</th>}
            <th scope="col" className="py-2 pr-4 font-medium">{t("type")}</th>
            <th scope="col" className="py-2 pr-4 font-medium">{t("status")}</th>
            <th scope="col" className="py-2 pr-4 font-medium">{t("joined")}</th>
            <th scope="col" className="py-2 font-medium">{t("ends")}</th>
          </tr>
        </thead>
        <tbody>
          {memberships.map((m) => {
            const name = [m.person.first_name, m.person.last_name].filter(Boolean).join(" ");
            return (
              <tr key={m.id} className="border-b border-line/70 last:border-0">
                {showPerson && (
                  <td className="py-2.5 pr-4">
                    <Link href={`/app/memberships/${m.id}`} className="font-medium underline-offset-2 hover:underline">
                      {m.person.deleted ? t("deletedPerson") : name || t("unnamed")}
                    </Link>
                  </td>
                )}
                <td className="py-2.5 pr-4">
                  {showPerson ? (
                    names.get(m.type_id) ?? "—"
                  ) : (
                    <Link href={`/app/memberships/${m.id}`} className="font-medium underline-offset-2 hover:underline">
                      {names.get(m.type_id) ?? t("membership")}
                    </Link>
                  )}
                </td>
                <td className="py-2.5 pr-4">
                  <StatusPill status={m.status} />
                </td>
                <td className="py-2.5 pr-4 whitespace-nowrap">{m.joined_on ? day(m.joined_on) : "—"}</td>
                <td className="py-2.5 whitespace-nowrap">{m.ends_on ? day(m.ends_on) : m.joined_on ? t("forLife") : "—"}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
