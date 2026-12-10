import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { PageTitle } from "@/components/dashboard/kit";
import { SettingsCard } from "@/components/settings/settings-card";
import { EditWebhook, WebhookActions } from "@/components/settings/webhooks";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { deleteWebhook, pauseWebhook, rotateWebhookSecret, testWebhook, updateWebhook } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.webhooks");
  return { title: `${t("title")} — Writ` };
}

// One endpoint: change it, pause it, test it, give it a new secret or
// remove it, and see what was sent to it in the last 30 days.
export default async function WebhookPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.webhooks");
  if (!can(ws.current.role, "webhook.manage")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const path = { tenant_id: ws.current.id, webhook_id: id };
  const [hook, sent] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/webhooks/{webhook_id}", { params: { path } })),
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/webhooks/{webhook_id}/deliveries", { params: { path, query: { limit: 50 } } })),
  ]);
  if (!hook.ok && hook.status === 404) notFound();
  const format = await getFormatter();
  const when = (iso: string) => format.dateTime(new Date(iso), { dateStyle: "medium", timeStyle: "short", timeZone: ws.current.timeZone });

  return (
    <div>
      <Link href="/app/settings/webhooks" className="text-[13px] text-muted hover:text-ink">
        ← {t("backToList")}
      </Link>
      {!hook.ok ? (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      ) : (
        <>
          <div className="mt-3">
            <PageTitle
              title={hook.data.description || t("endpoint")}
              description={hook.data.status === "paused" ? t("pausedBody") : hook.data.url}
              action={
                <WebhookActions
                  id={id}
                  name={hook.data.description || hook.data.url}
                  paused={hook.data.status === "paused"}
                  actions={{ pause: pauseWebhook, test: testWebhook, rotate: rotateWebhookSecret, remove: deleteWebhook }}
                />
              }
            />
          </div>
          <section aria-labelledby="edit-heading" className="mt-8">
            <SettingsCard headingId="edit-heading" title={t("details")} body={t("signingBody")}>
              <EditWebhook
                id={id}
                initial={{ url: hook.data.url, description: hook.data.description, events: hook.data.events, includePersonalData: hook.data.include_personal_data }}
                update={updateWebhook}
                packs={ws.current.packs}
              />
            </SettingsCard>
          </section>
          <section aria-labelledby="deliveries-heading" className="mt-8">
            <h2 id="deliveries-heading" className="text-[15px] font-semibold tracking-[-0.01em]">
              {t("deliveries")}
            </h2>
            <p className="mt-0.5 text-[13.5px] text-muted">{t("deliveriesBody")}</p>
            {!sent.ok ? (
              <LoadError title={t("loadError")} body={t("loadErrorBody")} />
            ) : sent.data.data.length === 0 ? (
              <p className="mt-4 text-[13.5px] text-muted">{t("noDeliveries")}</p>
            ) : (
              <ol className="mt-4 divide-y divide-line rounded-[20px] bg-white text-[13.5px] ring-1 ring-line">
                {sent.data.data.map((d) => (
                  <li key={d.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-5 py-3">
                    <time dateTime={d.created_at} className="w-44 shrink-0 text-muted tabular-nums">
                      {when(d.created_at)}
                    </time>
                    <code className="min-w-0 flex-1 text-[12.5px]">{d.event_type}</code>
                    <span className={d.status === "failed" ? "text-bad" : d.status === "pending" ? "text-muted" : ""}>
                      {t(`deliveryStatuses.${d.status}`)}
                      {d.response_status ? ` · ${d.response_status}` : ""}
                      {d.error ? ` · ${t(`deliveryErrors.${d.error}`)}` : ""}
                      {d.attempts > 1 ? ` · ${t("attempts", { count: d.attempts })}` : ""}
                    </span>
                  </li>
                ))}
              </ol>
            )}
          </section>
        </>
      )}
    </div>
  );
}
