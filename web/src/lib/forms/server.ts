import "server-only";

import { getTranslations } from "next-intl/server";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import type { InWorkspace } from "../workspace/server";

type Ctx = InWorkspace & { locale: Locale };

export type MailReady = { configured: boolean; fromName: string | null };

/**
 * Whether the workspace's email settings are set: an open form needs them
 * (decision 0023), and their name is who the form says is asking. Null when
 * they could not be read; the API still refuses an open form without them.
 */
export async function loadMailReady(ctx: Ctx): Promise<MailReady | null> {
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/mail-settings", { params: { path: { tenant_id: ctx.current.id } } }));
  const s = orProblem(got, ctx);
  return s ? { configured: s.configured, fromName: s.from_name ?? null } : null;
}

/**
 * The consent box's words in both languages, as the public page shows them
 * (SignupForm.consent), naming who is asking: the email settings' name, or
 * the workspace's until those are set.
 */
export async function consentWords(organisation: string): Promise<{ en: string; fr: string }> {
  const [en, fr] = await Promise.all([getTranslations({ locale: "en", namespace: "SignupForm" }), getTranslations({ locale: "fr", namespace: "SignupForm" })]);
  return { en: en("consent", { organisation }), fr: fr("consent", { organisation }) };
}
