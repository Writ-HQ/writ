import type { NextRequest } from "next/server";

import { routeDeps } from "@/lib/auth/route-deps";
import { finishSignIn } from "@/lib/auth/routes";

// Zitadel sends the visitor back here. Registered in Zitadel as the
// redirect URI: APP_URL + /api/auth/callback. See src/lib/auth/routes.ts.
export const dynamic = "force-dynamic";

export function GET(request: NextRequest) {
  return finishSignIn(request, routeDeps());
}
