"use client";

import { useFormatter, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";
import { useMemo } from "react";

import { columnsFor, DataTable } from "@/components/app/data-table";
import { Pager } from "@/components/app/pager";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { languagesOf } from "@/lib/email/email";
import type { MailTemplate } from "@/lib/email/templates";

import { UseTemplateButton } from "./template-actions";

const helper = columnsFor<MailTemplate>();

/** The workspace's templates, newest first, each ready to start a mailing from. */
export function TemplatesView({
  templates,
  nextCursor,
  start,
}: {
  templates: MailTemplate[];
  nextCursor: string | null;
  start: (locale: string, templateId: string, name: unknown) => Promise<ActionResult<{ id: string }>>;
}) {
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
            <Link href={`/app/email/templates/${row.original.id}`} className="line-clamp-2 min-w-[12rem] font-medium underline-offset-2 hover:underline">
              {row.original.name}
            </Link>
          ),
        }),
        helper.display({
          id: "languages",
          header: () => t("columns.languages"),
          cell: ({ row }) => <span className="whitespace-nowrap text-ink/75">{languagesOf(row.original).map((x) => t(`langShort.${x}`)).join(" · ")}</span>,
        }),
        helper.display({
          id: "when",
          header: () => t("columns.when"),
          cell: ({ row }) => (
            <span className="whitespace-nowrap text-ink/75">{t("edited", { date: format.dateTime(new Date(row.original.updated_at), { dateStyle: "medium" }) })}</span>
          ),
        }),
        helper.display({
          id: "use",
          header: () => <span className="sr-only">{t("templates.use")}</span>,
          cell: ({ row }) => <UseTemplateButton templateId={row.original.id} name={row.original.name} start={start} variant="secondary" />,
        }),
      ]),
    [t, format, start],
  );

  return (
    <div>
      <DataTable columns={columns} data={templates} label={t("templates.tableLabel")} empty={t("templates.empty")} />
      <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
    </div>
  );
}
