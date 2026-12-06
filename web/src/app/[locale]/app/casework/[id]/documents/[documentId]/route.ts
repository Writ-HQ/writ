import { hasLocale } from "next-intl";
import { NextResponse, type NextRequest } from "next/server";

import { routing } from "@/i18n/routing";
import { fileLink } from "@/lib/exports/exports";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

// Opens a document on a case (decision 0036). The browser never holds the
// API token, so the request comes through here: a deployed API answers
// with a five-minute link to the file in storage, where the browser is
// sent; with files in a folder (development) the API sends the file, which
// comes through here. The API refuses (409) a document whose malware scan
// has not passed. Under /app, so proxy.ts has refreshed the session first.
export const dynamic = "force-dynamic";

type Params = { locale: string; id: string; documentId: string };

export async function GET(_request: NextRequest, { params }: { params: Promise<Params> }) {
  const { locale, id, documentId } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id) || !isId(documentId)) return new NextResponse(null, { status: 404 });
  const ws = await requireWorkspace(locale);
  if (!can(ws.current.role, "case.read")) return new NextResponse(null, { status: 404 });

  let upstream: Response;
  let body: ReadableStream | undefined;
  try {
    const got = await ws.api.GET("/v1/tenants/{tenant_id}/cases/{case_id}/documents/{document_id}/file", {
      params: { path: { tenant_id: ws.current.id, case_id: id, document_id: documentId } },
      parseAs: "stream",
      // The link is for the browser: not followed here, where the token is.
      redirect: "manual",
    });
    upstream = got.response;
    body = (got.data as ReadableStream | undefined) ?? undefined;
  } catch {
    return new NextResponse(null, { status: 503 });
  }
  if (upstream.status === 303) {
    const link = fileLink(upstream.headers.get("Location"));
    if (!link) {
      console.error("cases: the API's document link was not an https URL");
      return new NextResponse(null, { status: 503 });
    }
    const res = NextResponse.redirect(link, 303);
    res.headers.set("Cache-Control", "no-store");
    res.headers.set("Referrer-Policy", "no-referrer");
    return res;
  }
  if (!upstream.ok || !body) {
    const status = upstream.status === 404 || upstream.status === 409 ? upstream.status : 503;
    return new NextResponse(null, { status });
  }
  return new NextResponse(body, {
    headers: {
      // Downloaded, never shown here: a document is the constituent's, not a page of the app.
      "Content-Type": "application/octet-stream",
      "Content-Disposition": upstream.headers.get("Content-Disposition") ?? "attachment",
      "Cache-Control": "private, no-store",
      "X-Content-Type-Options": "nosniff",
    },
  });
}
