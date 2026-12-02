/** A link to the same list, from the cursor `after` (or the first page when null). */
export function pageHref(path: string, params: URLSearchParams, after: string | null): string {
  const next = new URLSearchParams(params);
  if (after) next.set("after", after);
  else next.delete("after");
  const query = next.toString();
  return query ? `${path}?${query}` : path;
}
