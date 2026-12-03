import type { ApiResult } from "./call";

/**
 * Every page of a short list (tags, fields, saved lists, a team), up to
 * `maxPages` pages of 100. Longer lists are paged by the screen instead.
 */
export async function allPages<T>(
  fetchPage: (query: { limit: number; cursor?: string }) => Promise<ApiResult<{ data: T[]; page: { next_cursor?: string | null } }>>,
  maxPages = 5,
): Promise<ApiResult<T[]>> {
  const all: T[] = [];
  let cursor: string | undefined;
  for (let page = 0; page < maxPages; page++) {
    const got = await fetchPage({ limit: 100, ...(cursor ? { cursor } : {}) });
    if (!got.ok) return got;
    all.push(...got.data.data);
    cursor = got.data.page.next_cursor ?? undefined;
    if (!cursor) break;
  }
  return { ok: true, data: all };
}
