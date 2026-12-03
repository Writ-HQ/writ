"use client";

import { createColumnHelper, tableFeatures, useTable, type ColumnDef, type RowData } from "@tanstack/react-table";
import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

// The app's tables: TanStack Table for the model, our markup for the rest.
// Sorting, filtering and paging happen on the server (the API pages with
// cursors), so the table needs no features of its own.

export const coreFeatures = tableFeatures({});
type Core = typeof coreFeatures;

/** A column helper for rows of T. Call it at module scope, so columns stay stable. */
export function columnsFor<T extends RowData>() {
  return createColumnHelper<Core, T>();
}

export type Columns<T extends RowData> = ColumnDef<Core, T, any>[]; // eslint-disable-line @typescript-eslint/no-explicit-any

export function DataTable<T extends RowData & { id: string }>({
  columns,
  data,
  label,
  empty,
  className,
}: {
  /** Defined at module scope or memoised: a new array rebuilds the table. */
  columns: Columns<T>;
  data: T[];
  /** The table's accessible name. */
  label: string;
  /** Shown in place of the rows when there are none. */
  empty?: ReactNode;
  className?: string;
}) {
  const table = useTable({ features: coreFeatures, columns, data, getRowId: (row) => row.id });
  const rows = table.getRowModel().rows;
  return (
    <div className={cn("overflow-x-auto rounded-[20px] bg-white ring-1 ring-line", className)}>
      <table className="w-full border-collapse text-left text-[13.5px]" aria-label={label}>
        <thead>
          {table.getHeaderGroups().map((group) => (
            <tr key={group.id} className="border-b border-line">
              {group.headers.map((header) => (
                <th key={header.id} scope="col" className="px-4 py-3 text-[12px] font-medium tracking-[0.01em] whitespace-nowrap text-muted">
                  {header.isPlaceholder ? null : <table.FlexRender header={header} />}
                </th>
              ))}
            </tr>
          ))}
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id} className="border-b border-line last:border-0">
              {row.getAllCells().map((cell) => (
                <td key={cell.id} className="px-4 py-3 align-middle">
                  <table.FlexRender cell={cell} />
                </td>
              ))}
            </tr>
          ))}
          {rows.length === 0 && empty && (
            <tr>
              <td colSpan={columns.length} className="px-4 py-10 text-center text-muted">
                {empty}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
