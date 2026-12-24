import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import { z } from "zod";

import { AskBox } from "@/components/ask/ask-box";
import { Exchange } from "@/components/ask/conversation";
import type { PlanSetup } from "@/components/ask/plan";
import { RefreshWhile } from "@/components/app/refresh-while";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { getMe } from "@/lib/api/server";
import { answering, type AskConversation } from "@/lib/ask/ask";
import { redirectForProblem } from "@/lib/auth/server";
import { summarizeFilter, type Words } from "@/lib/lists/lists";
import { readiness } from "@/lib/mailboxes/emails";
import { loadFields, loadTags, orProblem } from "@/lib/people/server";
import { loadListRidings, ridingNames } from "@/lib/places/server";
import { loadTaskTeam } from "@/lib/tasks/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { approvePlan, askQuestion } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Dashboard.nav");
  // Never the question: titles end up in browser history.
  return { title: `${t("ask")} | Writ` };
}

/** What showing plans needs, read only when the conversation has one. */
async function planSetup(ctx: Parameters<typeof loadTaskTeam>[0], c: AskConversation | null): Promise<PlanSetup> {
  const items = c?.messages.flatMap((m) => m.plan?.items ?? []) ?? [];
  if (!items.length) return { approve: approvePlan, team: [], me: "", lists: {}, mailbox: "unavailable" };
  const kept = items.filter((it) => it.kind === "list" && it.filter);
  const mails = items.some((it) => it.kind === "email");
  const [me, team, tags, fields, ridings, mailbox] = await Promise.all([
    getMe(ctx.session),
    loadTaskTeam(ctx),
    kept.length ? loadTags(ctx) : [],
    kept.length ? loadFields(ctx) : [],
    kept.some((it) => it.filter?.district_id) ? loadListRidings(ctx) : [],
    mails ? callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/mailbox", { params: { path: { tenant_id: ctx.current.id } } })) : null,
  ]);
  if (!me.ok) redirectForProblem(me.problem, ctx.session, ctx.locale);
  const words = (await getTranslations("App.lists.describe")) as unknown as Words;
  const names = { tags, fields, districts: ridingNames(ridings, ctx.locale) };
  return {
    approve: approvePlan,
    team,
    me: me.data.id,
    lists: Object.fromEntries(kept.map((it) => [it.id, summarizeFilter(it.filter!, names, words, ctx.locale)])),
    mailbox: readiness(mailbox?.ok ? mailbox.data : null),
  };
}

// One of the caller's conversations with Writ (decision 0102); anyone
// else's is not found.
export default async function AskConversationPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !z.uuid().safeParse(id).success) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.ask");
  const tn = await getTranslations("Dashboard.nav");
  if (!can(ws.current.role, "case.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/ask/{conversation_id}", { params: { path: { tenant_id: ws.current.id, conversation_id: id } } }),
  );
  if (!got.ok && got.status === 404) notFound();
  const conversation = orProblem(got, { ...ws, locale });
  const plans = await planSetup({ ...ws, locale }, conversation);

  return (
    <div className="max-w-3xl">
      <Link href="/app/ask" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("newQuestion")}
      </Link>
      <h1 className="sr-only">{tn("ask")}</h1>
      {conversation ? (
        <>
          <RefreshWhile active={answering(conversation)} everyMs={1500} />
          <div className="mt-6 flex flex-col gap-8">
            {conversation.messages.map((m) => (
              <Exchange key={m.id} message={m} conversationId={conversation.id} plans={plans} />
            ))}
          </div>
          <Card className="mt-8">
            {conversation.can_ask ? (
              <AskBox conversationId={conversation.id} busy={answering(conversation)} ask={askQuestion} />
            ) : (
              <p className="text-[15px] text-muted">{t("full")}</p>
            )}
          </Card>
        </>
      ) : (
        <div className="mt-6">
          <LoadError title={t("loadError")} body={t("loadErrorBody")} />
        </div>
      )}
    </div>
  );
}
