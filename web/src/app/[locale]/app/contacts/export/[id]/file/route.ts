import { hasLocale } from "next-intl";
import { NextResponse, type NextRequest } from "next/server";

import { routing } from "@/i18n/routing";
import { fileName } from "@/lib/exports/exports";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

// Downloads an export's file (decision 0020). The browser never holds the
// API token, so the file comes through here: the API checks that the user
// is the one who asked for it, and records the download. Under /app, so
// proxy.ts has refreshed the session first.
export const dynamic = "force-dynamic";

export async function GET(_request: NextRequest, { params }: { params: Promise<{ locale: string; id: string }> }) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) return new NextResponse(null, { status: 404 });
  const ws = await requireWorkspace(locale);
  if (!can(ws.current.role, "export.manage")) return new NextResponse(null, { status: 404 });

  let upstream: Response;
  let body: ReadableStream | undefined;
  try {
    const got = await ws.api.GET("/v1/tenants/{tenant_id}/exports/{export_id}/file", {
      params: { path: { tenant_id: ws.current.id, export_id: id } },
      parseAs: "stream",
    });
    upstream = got.response;
    body = (got.data as ReadableStream | undefined) ?? undefined;
  } catch {
    return NextResponse.redirect(new URL(`/${locale}/app/contacts/export?problem=unavailable`, _request.url), 303);
  }
  if (!upstream.ok || !body) {
    // Expired, not theirs, or gone: back to the exports page, which says what there is.
    const problem = upstream.status === 409 || upstream.status === 404 ? "gone" : "unavailable";
    return NextResponse.redirect(new URL(`/${locale}/app/contacts/export?problem=${problem}`, _request.url), 303);
  }
  return new NextResponse(body, {
    headers: {
      "Content-Type": "text/csv; charset=utf-8",
      "Content-Disposition": `attachment; filename="${fileName(upstream.headers.get("Content-Disposition"))}"`,
      "Cache-Control": "no-store",
      "X-Content-Type-Options": "nosniff",
    },
  });
}
