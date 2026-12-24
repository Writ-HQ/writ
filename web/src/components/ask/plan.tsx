"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button, buttonStyles } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { approvalOf, draftOf, draftReady, groupByFacts, madeHref, PLAN_TEXT_MAX, sourceHref, type AskPlan, type AskPlanItem, type PlanDraft } from "@/lib/ask/ask";
import { cn } from "@/lib/cn";
import { MAX_EMAIL_SUBJECT, validSubject, type MailboxReadiness } from "@/lib/mailboxes/emails";

export type PlanSetup = {
  approve: (locale: string, conversationId: string, messageId: string, items: unknown) => Promise<ActionResult>;
  /** Whom a task can be for. */
  team: { id: string; name: string }[];
  /** The signed-in user's id. */
  me: string;
  /** Who each list keeps, in words, by item id. */
  lists: Record<string, string>;
  /** Whether the reader can send from their own mailbox. */
  mailbox: MailboxReadiness;
};

/**
 * What Writ prepared with an answer (decision 0103): each item can be
 * changed or left out, and nothing is done until the reader approves it.
 * Emails go from the reader's own mailbox, after a last look at the dates
 * and amounts in them (decision 0104).
 */
export function Plan({ plan, conversationId, messageId, setup }: { plan: AskPlan; conversationId: string; messageId: string; setup: PlanSetup }) {
  const t = useTranslations("App.ask.plan");
  const locale = useLocale();
  const format = useFormatter();
  const approving = useAction(setup.approve);
  const [drafts, setDrafts] = useState<Record<string, PlanDraft>>({});
  const [off, setOff] = useState<ReadonlySet<string>>(new Set());
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());

  const [checking, setChecking] = useState(false);

  // Nobody can approve an email to someone who may not get one.
  const leftOut = plan.items.filter((it) => it.status === "left_out");
  const items = plan.items.filter((it) => it.status !== "left_out");
  const waiting = items.filter((it) => it.status !== "done");
  const canSend = setup.mailbox === "working";
  const chosen = plan.expired ? [] : waiting.filter((it) => !off.has(it.id) && (it.kind !== "email" || canSend));
  const emails = chosen.filter((it) => it.kind === "email");
  const noMailbox = !plan.expired && !canSend && waiting.some((it) => it.kind === "email");
  const value = (it: AskPlanItem) => drafts[it.id] ?? draftOf(it, setup.me);
  const toggle = (set: ReadonlySet<string>, id: string) => {
    const next = new Set(set);
    if (!next.delete(id)) next.add(id);
    return next;
  };

  const start = () => {
    // An empty text would refuse the whole plan: open it instead.
    const blank = chosen.filter((it) => !draftReady(it, value(it)));
    if (blank.length) return setOpen((s) => new Set([...s, ...blank.map((it) => it.id)]));
    if (emails.length) return setChecking(true);
    void approve();
  };
  const approve = async () => {
    const result = await approving.run([locale, conversationId, messageId, chosen.map((it) => approvalOf(it, value(it)))], undefined, {
      conflict: t("over"),
      mailbox_required: t("noMailbox"),
      mailbox_needs_reconnect: t("reconnect"),
      provider_not_configured: t("noMail"),
    });
    setChecking(false);
    if (result.ok) {
      setOpen(new Set());
      setDrafts({});
    }
  };

  return (
    <section aria-label={t("title")} className="rounded-2xl p-4 ring-1 ring-line sm:p-5">
      <h3 className="text-[16px] font-medium">{t("title")}</h3>
      <p className="mt-0.5 text-[14px] text-muted">{items.length === 0 ? t("nobody") : waiting.length === 0 ? t("allDone") : plan.expired ? t("over") : t(waiting.length < items.length ? "someDone" : "nothingYet")}</p>
      <ul className="mt-3 divide-y divide-line">
        {items.map((it) => (
          <Item
            key={it.id}
            item={it}
            draft={value(it)}
            setup={setup}
            locked={plan.expired || it.status === "done"}
            blocked={it.kind === "email" && !canSend}
            short={items.length > SHOWN_WHOLE}
            busy={approving.pending}
            on={!off.has(it.id)}
            editing={open.has(it.id)}
            onToggle={() => setOff((s) => toggle(s, it.id))}
            onEdit={() => setOpen((s) => toggle(s, it.id))}
            onChange={(d) => setDrafts((all) => ({ ...all, [it.id]: d }))}
          />
        ))}
      </ul>
      {items.some((it) => it.kind === "email" && it.status === "done") && <p className="mt-2 text-[14px] text-muted">{t("sentNote")}</p>}
      {leftOut.length > 0 && (
        <div className="mt-2 border-t border-line pt-3">
          <h4 className="text-[14.5px] font-medium">{t("leftOut")}</h4>
          <ul className="mt-1 flex flex-col gap-0.5 text-[14.5px] text-muted">
            {leftOut.map((it) => (
              <li key={it.id}>
                <Link href={`/app/contacts/${it.person_id}`} className="text-accent underline-offset-2 hover:underline">
                  {it.about || t("unnamed")}
                </Link>{" "}
                · {t(`leftOutWhy.${leftOutReason(it.problem)}`)}
              </li>
            ))}
          </ul>
        </div>
      )}
      {noMailbox && (
        <div role="note" className="mt-4 rounded-xl bg-panel p-4 text-[14.5px]">
          <p>{setup.mailbox === "unavailable" ? t("noMail") : setup.mailbox === "none" ? t("noMailbox") : t("reconnect")}</p>
          {setup.mailbox !== "unavailable" && (
            <Link href="/app/settings/email" className={buttonStyles({ variant: "secondary", size: "sm", className: "mt-3" })}>
              {t("connect")}
            </Link>
          )}
        </div>
      )}
      {!plan.expired && waiting.length > 0 && (
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
          <p className="text-[13.5px] text-muted">{t("until", { day: format.dateTime(new Date(plan.expires_at), { dateStyle: "medium" }) })}</p>
          <Button variant="primary" disabled={chosen.length === 0} pending={approving.pending} onClick={start}>
            {t(emails.length > 0 && emails.length === chosen.length ? "review" : "approve", { count: chosen.length })}
          </Button>
        </div>
      )}
      <Dialog open={checking} onOpenChange={(o) => !approving.pending && setChecking(o)} title={t("check.title", { count: emails.length })} description={t("check.from")}>
        <ul className="flex max-h-[50vh] flex-col gap-3 overflow-y-auto text-[15px] leading-[1.5]">
          {groupByFacts(emails, (it) => `${value(it).subject}\n${value(it).text}`).map(({ facts, items: to }) => (
            <li key={to.map((it) => it.id).join()}>
              {to.map((it) => (
                <p key={it.id} className="font-medium break-words">
                  {it.about || t("unnamed")} <span className="font-normal text-muted">{it.to}</span>
                </p>
              ))}
              {facts.length > 0 ? (
                <ul className="mt-0.5 list-disc pl-5">
                  {facts.map((f) => (
                    <li key={f}>{f}</li>
                  ))}
                </ul>
              ) : (
                <p className="text-muted">{t("check.none")}</p>
              )}
            </li>
          ))}
        </ul>
        {chosen.length > emails.length && <p className="mt-3 text-[14.5px] text-muted">{t("check.others", { count: chosen.length - emails.length })}</p>}
        <div className="mt-6 flex justify-end gap-2">
          <Button onClick={() => setChecking(false)} disabled={approving.pending}>
            {t("check.back")}
          </Button>
          <Button variant="primary" pending={approving.pending} onClick={() => void approve()}>
            {t("check.send", { count: emails.length })}
          </Button>
        </div>
      </Dialog>
    </section>
  );
}

/** With more items than this, an email shows its beginning until it is opened. */
const SHOWN_WHOLE = 4;

function leftOutReason(problem: AskPlanItem["problem"]) {
  return problem === "refuses_email" || problem === "bounced" ? problem : "no_address";
}

function Item({
  item,
  draft,
  setup,
  locked,
  blocked,
  short,
  busy,
  on,
  editing,
  onToggle,
  onEdit,
  onChange,
}: {
  item: AskPlanItem;
  draft: PlanDraft;
  setup: PlanSetup;
  /** Done, or the plan is over. */
  locked: boolean;
  /** An email its reader has no mailbox to send from. */
  blocked: boolean;
  short: boolean;
  busy: boolean;
  on: boolean;
  editing: boolean;
  onToggle: () => void;
  onEdit: () => void;
  onChange: (d: PlanDraft) => void;
}) {
  const t = useTranslations("App.ask.plan");
  const format = useFormatter();
  const done = item.status === "done";
  const name = (id: string) => (id === setup.me ? t("you") : (setup.team.find((m) => m.id === id)?.name ?? t("formerMember")));
  const source = sourceHref(item);
  const made = madeHref(item);
  const email = item.kind === "email";
  const about = item.case_number !== null && !email ? t("case", { number: String(item.case_number), summary: item.about }) : item.about;

  return (
    <li className="flex flex-wrap items-start gap-x-3 py-3 sm:flex-nowrap">
      {locked ? (
        <span className="mt-1 flex size-4 shrink-0 items-center justify-center" aria-hidden="true">
          {done && (
            <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.8">
              <path d="M3.5 8.5l3 3 6-7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          )}
        </span>
      ) : (
        <input type="checkbox" className="mt-1 size-4 shrink-0 accent-ink" aria-label={t("include", { text: email ? item.about : draft.text })} checked={on && !blocked} disabled={busy || blocked} onChange={onToggle} />
      )}
      <div className="min-w-0 basis-[calc(100%-1.75rem)] sm:flex-1 sm:basis-0">
        <p className="text-[13.5px] text-muted">
          {t(`kinds.${item.kind}`)}
          {done && <span> · {email ? t("queued") : t("done")}</span>}
          {email && item.case_number !== null && <span> · {t("aboutCase", { number: String(item.case_number) })}</span>}
        </p>
        {email && (
          <p className="text-[14px] break-words">
            <Link href={`/app/contacts/${item.person_id}`} className="text-accent underline-offset-2 hover:underline">
              {item.about || t("unnamed")}
            </Link>{" "}
            <span className="text-muted">{item.to}</span>
          </p>
        )}
        {editing && !locked ? (
          <Fields item={item} draft={draft} setup={setup} onChange={onChange} />
        ) : (
          <>
            {email && <p className="mt-1 text-[15.5px] font-medium break-words">{draft.subject}</p>}
            <p className={cn("text-[15.5px] leading-[1.5] break-words whitespace-pre-wrap", email && short && !locked && "line-clamp-5")}>{draft.text}</p>
          </>
        )}
        {!(editing && !locked) && item.kind === "task" && (
          <p className="mt-0.5 text-[14px] text-muted">
            {t("for", { name: name(draft.assignee_id) })}
            {draft.due_on && <span> · {t("due", { day: format.dateTime(new Date(`${draft.due_on}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" }) })}</span>}
          </p>
        )}
        {item.kind === "list" && (
          <p className="mt-0.5 text-[14px] text-muted">
            {setup.lists[item.id]} {t("matches", { count: item.matches ?? 0 })}
          </p>
        )}
        {source && about && !email && (
          <p className="mt-0.5 text-[14px]">
            <Link href={source} className="text-accent underline-offset-2 hover:underline">
              {about}
            </Link>
          </p>
        )}
        {item.problem && (
          <p role="alert" className="mt-1 text-[14px] text-bad">
            {t(`problems.${item.problem}`)}
          </p>
        )}
        {made && (
          <p className="mt-0.5 text-[14px]">
            <Link href={made} className="font-medium text-accent underline-offset-2 hover:underline">
              {t(`open.${item.kind}`)}
            </Link>
          </p>
        )}
      </div>
      {!locked && (
        <Button size="sm" variant="ghost" className="ml-4 sm:ml-0" aria-expanded={editing} disabled={busy} onClick={onEdit}>
          {editing ? t("close") : email && short ? t("read") : t("change")}
        </Button>
      )}
    </li>
  );
}

function Fields({ item, draft, setup, onChange }: { item: AskPlanItem; draft: PlanDraft; setup: PlanSetup; onChange: (d: PlanDraft) => void }) {
  const t = useTranslations("App.ask.plan");
  const set = (key: keyof PlanDraft) => (e: { target: { value: string } }) => onChange({ ...draft, [key]: e.target.value });
  const team = setup.team.some((m) => m.id === setup.me) ? setup.team : [{ id: setup.me, name: "" }, ...setup.team];
  // Someone who left stays shown until another is chosen.
  const choices = item.kind !== "task" || team.some((m) => m.id === draft.assignee_id) ? team : [...team, { id: draft.assignee_id, name: t("formerMember") }];
  return (
    <div className="mt-2 flex flex-col gap-3">
      {item.kind === "email" && (
        <Field label={t("fields.subject")} error={validSubject(draft.subject) ? undefined : t("needed")}>
          {(p) => <Input {...p} maxLength={MAX_EMAIL_SUBJECT} value={draft.subject} onChange={set("subject")} autoComplete="off" />}
        </Field>
      )}
      <Field label={t(`fields.${item.kind}`)} error={draft.text.trim() ? undefined : t("needed")}>
        {(p) =>
          item.kind === "case_note" || item.kind === "email" ? (
            <Textarea {...p} rows={item.kind === "email" ? 9 : 4} maxLength={PLAN_TEXT_MAX[item.kind]} value={draft.text} onChange={set("text")} />
          ) : (
            <Input {...p} maxLength={PLAN_TEXT_MAX[item.kind]} value={draft.text} onChange={set("text")} autoComplete="off" />
          )
        }
      </Field>
      {item.kind === "task" && (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t("fields.assignee")}>
            {(p) => (
              <Select {...p} value={draft.assignee_id} onChange={set("assignee_id")}>
                {choices.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.id === setup.me ? t("me") : m.name}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Field label={t("fields.due")}>{(p) => <Input {...p} type="date" min="2000-01-01" max="2999-12-31" value={draft.due_on} onChange={set("due_on")} />}</Field>
        </div>
      )}
    </div>
  );
}
