"use client";

import { useFormatter, useTranslations } from "next-intl";

import { changeLines, type CaseEvent, type Teammate, type Topic } from "@/lib/cases/cases";

const known = ["summary", "status", "topic_id", "assignee_id", "due_on", "agency", "agency_contact", "agency_reference", "consent_to_act", "consent_to_act_on"] as const;
type Known = (typeof known)[number];

/** Everything that happened to a case, newest first, with who did it. */
export function CaseHistory({ events, topics, team }: { events: CaseEvent[] | null; topics: Topic[]; team: Teammate[] }) {
  const t = useTranslations("App.case");
  const ts = useTranslations("App.cases.status");
  const tf = useTranslations("App.caseForm");
  const format = useFormatter();
  if (events === null) return <p className="text-[13.5px] text-muted">{t("historyError")}</p>;
  if (events.length === 0) return <p className="text-[13.5px] text-muted">{t("noHistory")}</p>;

  const value = (field: string, v: string | null) => {
    if (v === null) return t("empty");
    if (field === "status") return ts(v as "open");
    if (field === "consent_to_act") return tf(`consentKinds.${v as "none"}`);
    if (field === "due_on" || field === "consent_to_act_on") return format.dateTime(new Date(`${v}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
    return v;
  };

  return (
    <ol className="flex flex-col gap-3 text-[13px]">
      {events.map((e) => {
        const lines = changeLines(e, { topics, team });
        const merged = e.action === "changed" && "person_id" in e.changes;
        return (
          <li key={e.id}>
            <p className="text-[12px] text-muted">
              {e.actor?.display_name || t("formerMember")} · {format.dateTime(new Date(e.created_at), { dateStyle: "medium", timeStyle: "short" })}
            </p>
            <p className="mt-0.5">{merged ? t("actions.merged") : t(`actions.${e.action}`)}</p>
            {e.action === "changed" && lines.length > 0 && (
              <ul className="mt-1 flex flex-col gap-0.5 text-ink/75">
                {lines.map((l) => (
                  <li key={l.field}>
                    {(known as readonly string[]).includes(l.field) ? t(`fields.${l.field as Known}`) : l.field}: {value(l.field, l.from)} → {value(l.field, l.to)}
                  </li>
                ))}
              </ul>
            )}
          </li>
        );
      })}
    </ol>
  );
}
