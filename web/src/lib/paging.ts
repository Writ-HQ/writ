/** How many rows one page of any list in the app shows, at most; the pager goes to the next. */
export const LIST_PAGE = 15;

/** How many contacts a page of the contacts list (or of a saved list, or of a search) shows. */
export const CONTACTS_PER_PAGE = LIST_PAGE;

/** A link to the same list, from the cursor `after` (or the first page when null). */
export function pageHref(path: string, params: URLSearchParams, after: string | null): string {
  const next = new URLSearchParams(params);
  if (after) next.set("after", after);
  else next.delete("after");
  const query = next.toString();
  return query ? `${path}?${query}` : path;
}
