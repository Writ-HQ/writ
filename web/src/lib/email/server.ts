import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { MailSettings } from "./email";

type Ctx = InWorkspace & { locale: Locale };

/** The workspace's mail settings, or null when the role may not read them or they could not be loaded. */
export async function loadMailSettings(ctx: Ctx): Promise<MailSettings | null> {
  if (!can(ctx.current.role, "mailing.write")) return null;
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/mail-settings", { params: { path: { tenant_id: ctx.current.id } } }));
  return orProblem(got, ctx);
}
