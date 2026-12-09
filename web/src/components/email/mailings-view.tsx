"use client";

import { useFormatter, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";
import { useMemo } from "react";

import { columnsFor, DataTable } from "@/components/app/data-table";
import { Pager } from "@/components/app/pager";
import { Link } from "@/i18n/navigation";
import { audienceOf, languagesOf, type Mailing } from "@/lib/email/email";

import { MailingStatusBadge } from "./status";

const helper = columnsFor<Mailing>();

/** The workspace's mailings, newest first, paged with the API's cursor. */
export function MailingsView({ mailings, nextCursor, lists }: { mailings: Mailing[]; nextCursor: string | null; lists: { id: string; name: string }[] }) {
  const t = useTranslations("App.email");
  const format = useFormatter();
  const fullPath = useFullPathname();
  const params = useSearchParams();

  const columns = useMemo(
    () =>
      helper.columns([
        helper.accessor("name", {
          header: () => t("columns.name"),
          cell: ({ row }) => (
            <Link href={`/app/email/${row.original.id}`} className="line-clamp-2 min-w-[12rem] font-medium underline-offset-2 hover:underline">
              {row.original.name}
            </Link>
          ),
        }),
        helper.accessor("status", { header: () => t("columns.status"), cell: ({ getValue }) => <MailingStatusBadge status={getValue()} /> }),
        helper.display({
          id: "audience",
          header: () => t("columns.audience"),
          cell: ({ row }) => {
            const a = audienceOf(row.original.list_id, lists);
            return <span className="whitespace-nowrap text-ink/75">{a.kind === "list" ? a.name : t(`audience.${a.kind}`)}</span>;
          },
        }),
        helper.display({
          id: "languages",
          header: () => t("columns.languages"),
          cell: ({ row }) => {
            const l = languagesOf(row.original);
            return <span className="whitespace-nowrap text-ink/75">{l.length ? l.map((x) => t(`langShort.${x}`)).join(" · ") : "—"}</span>;
          },
        }),
        helper.display({
          id: "recipients",
          header: () => t("columns.recipients"),
          cell: ({ row }) => <span className="tabular-nums text-ink/75">{row.original.recipient_count == null ? "—" : format.number(row.original.recipient_count)}</span>,
        }),
        helper.display({
          id: "when",
          header: () => t("columns.when"),
          cell: ({ row }) => {
            const m = row.original;
            const date = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium" });
            return (
              <span className="whitespace-nowrap text-ink/75">
                {m.status === "scheduled" && m.scheduled_at
                  ? t("scheduledFor", { date: format.dateTime(new Date(m.scheduled_at), { dateStyle: "medium", timeStyle: "short" }) })
                  : m.status === "draft" || !m.started_at
                    ? t("edited", { date: date(m.updated_at) })
                    : t("sentOn", { date: date(m.started_at) })}
              </span>
            );
          },
        }),
      ]),
    [t, format, lists],
  );

  return (
    <div>
      <DataTable columns={columns} data={mailings} label={t("tableLabel")} empty={t("empty")} />
      <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
    </div>
  );
}
