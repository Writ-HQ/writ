import { hasLocale } from "next-intl";
import { NextResponse, type NextRequest } from "next/server";

import { routing } from "@/i18n/routing";
import { fileLink } from "@/lib/exports/exports";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

// Shows a mailing's picture (decision 0052), as an <img> asks for it. The
// browser never holds the API token, so the request comes through here: a
// deployed API answers with a five-minute link to the picture in storage,
// where the browser is sent; with files in a folder (development) the API
// sends the picture, which comes through here. Under /app, so proxy.ts has
// refreshed the session first.
export const dynamic = "force-dynamic";

export async function GET(_request: NextRequest, { params }: { params: Promise<{ locale: string; id: string }> }) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) return new NextResponse(null, { status: 404 });
  const ws = await requireWorkspace(locale);
  if (!can(ws.current.role, "mailing.write")) return new NextResponse(null, { status: 404 });

  let upstream: Response;
  let body: ReadableStream | undefined;
  try {
    const got = await ws.api.GET("/v1/tenants/{tenant_id}/mailings/{mailing_id}/picture", {
      params: { path: { tenant_id: ws.current.id, mailing_id: id } },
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
      console.error("email: the API's picture link was not an https URL");
      return new NextResponse(null, { status: 503 });
    }
    const res = NextResponse.redirect(link, 303);
    res.headers.set("Cache-Control", "no-store");
    res.headers.set("Referrer-Policy", "no-referrer");
    return res;
  }
  if (!upstream.ok || !body) return new NextResponse(null, { status: upstream.status === 404 ? 404 : 503 });
  return new NextResponse(body, {
    headers: { "Content-Type": "image/jpeg", "Cache-Control": "private, no-store", "X-Content-Type-Options": "nosniff" },
  });
}
