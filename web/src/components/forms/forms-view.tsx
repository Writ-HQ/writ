"use client";

import { useLocale, useTranslations } from "next-intl";
import { usePathname as useFullPathname, useSearchParams } from "next/navigation";
import { useMemo } from "react";

import { columnsFor, DataTable } from "@/components/app/data-table";
import { Pager } from "@/components/app/pager";
import { Link } from "@/i18n/navigation";
import { formTitle, type SignupForm } from "@/lib/forms/forms";

import { FormStatusBadge } from "./status";

const helper = columnsFor<SignupForm>();

/** The workspace's signup forms, newest first, with their counts. */
export function FormsView({ forms, nextCursor }: { forms: SignupForm[]; nextCursor: string | null }) {
  const t = useTranslations("App.forms");
  const locale = useLocale();
  const fullPath = useFullPathname();
  const params = useSearchParams();

  const columns = useMemo(
    () =>
      helper.columns([
        helper.accessor("name", {
          header: () => t("columns.name"),
          cell: ({ row }) => (
            <Link href={`/app/forms/${row.original.id}`} className="font-medium underline-offset-2 hover:underline">
              {row.original.name}
            </Link>
          ),
        }),
        helper.display({
          id: "title",
          header: () => t("columns.title"),
          cell: ({ row }) => <span className="line-clamp-2 min-w-[12rem] text-ink/75">{formTitle(row.original, locale)}</span>,
        }),
        helper.display({ id: "confirmed", header: () => t("columns.confirmed"), cell: ({ row }) => <span className="tabular-nums">{row.original.stats.confirmed}</span> }),
        helper.display({ id: "pending", header: () => t("columns.pending"), cell: ({ row }) => <span className="tabular-nums text-ink/75">{row.original.stats.pending}</span> }),
        helper.accessor("status", { header: () => t("columns.status"), cell: ({ getValue }) => <FormStatusBadge status={getValue()} /> }),
      ]),
    [t, locale],
  );

  return (
    <div className="mt-6">
      <DataTable columns={columns} data={forms} label={t("tableLabel")} empty={t("empty")} />
      <Pager className="mt-4" path={fullPath} params={new URLSearchParams(params)} nextCursor={nextCursor} />
    </div>
  );
}
