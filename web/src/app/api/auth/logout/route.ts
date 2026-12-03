import type { NextRequest } from "next/server";

import { routeDeps } from "@/lib/auth/route-deps";
import { signOut } from "@/lib/auth/routes";

// Signs out, here and at Zitadel. POST only, from a form on this site.
// See src/lib/auth/routes.ts.
export const dynamic = "force-dynamic";

export function POST(request: NextRequest) {
  return signOut(request, routeDeps());
}
