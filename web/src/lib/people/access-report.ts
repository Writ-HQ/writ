import type { ApiResult } from "@/lib/api/call";

// An access report gathers every page of each list about a person
// (decision 0042). PAGE is the API's largest page; MAX_PAGES keeps a
// runaway list from holding the page open, and says so when it stops.
export const PAGE = 100;
export const MAX_PAGES = 50;

export type Page<T> = { data: T[]; page: { next_cursor?: string | null } };

export type Collected<T> = { ok: true; items: T[]; complete: boolean } | { ok: false };

// collect reads one list to its end, or to MAX_PAGES pages.
export async function collect<T>(
  fetchPage: (cursor: string | undefined) => Promise<ApiResult<Page<T>>>,
  maxPages = MAX_PAGES,
): Promise<Collected<T>> {
  const items: T[] = [];
  let cursor: string | undefined;
  for (let i = 0; i < maxPages; i++) {
    const got = await fetchPage(cursor);
    if (!got.ok) return { ok: false };
    items.push(...got.data.data);
    const next = got.data.page.next_cursor;
    if (!next) return { ok: true, items, complete: true };
    cursor = next;
  }
  return { ok: true, items, complete: false };
}

// reportFileName is the suggested name when the report is saved as a
// PDF: no name of the person, only the date it was made.
export function reportFileName(date: string): string {
  return `access-report-${date}`;
}
