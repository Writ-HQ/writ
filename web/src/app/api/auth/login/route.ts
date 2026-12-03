import type { NextRequest } from "next/server";

import { routeDeps } from "@/lib/auth/route-deps";
import { startSignIn } from "@/lib/auth/routes";

// Starts a sign-in at Zitadel: /api/auth/login?locale=fr&returnTo=/fr/app.
// See src/lib/auth/routes.ts.
export const dynamic = "force-dynamic";

export function GET(request: NextRequest) {
  return startSignIn(request, routeDeps());
}
