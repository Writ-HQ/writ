"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { approvalOf, draftOf, madeHref, PLAN_TEXT_MAX, sourceHref, type AskPlan, type AskPlanItem, type PlanDraft } from "@/lib/ask/ask";

export type PlanSetup = {
  approve: (locale: string, conversationId: string, messageId: string, items: unknown) => Promise<ActionResult>;
  /** Whom a task can be for. */
  team: { id: string; name: string }[];
  /** The signed-in user's id. */
  me: string;
  /** Who each list keeps, in words, by item id. */
  lists: Record<string, string>;
};

/**
 * What Writ prepared with an answer (decision 0103): each item can be
 * changed or left out, and nothing is done until the reader approves it.
 */
export function Plan({ plan, conversationId, messageId, setup }: { plan: AskPlan; conversationId: string; messageId: string; setup: PlanSetup }) {
  const t = useTranslations("App.ask.plan");
  const locale = useLocale();
  const format = useFormatter();
  const approving = useAction(setup.approve);
  const [drafts, setDrafts] = useState<Record<string, PlanDraft>>({});
  const [off, setOff] = useState<ReadonlySet<string>>(new Set());
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());

  const waiting = plan.items.filter((it) => it.status !== "done");
  const chosen = plan.expired ? [] : waiting.filter((it) => !off.has(it.id));
  const value = (it: AskPlanItem) => drafts[it.id] ?? draftOf(it, setup.me);
  const toggle = (set: ReadonlySet<string>, id: string) => {
    const next = new Set(set);
    if (!next.delete(id)) next.add(id);
    return next;
  };

  const approve = async () => {
    // An empty text would refuse the whole plan: open it instead.
    const blank = chosen.filter((it) => !value(it).text.trim());
    if (blank.length) return setOpen((s) => new Set([...s, ...blank.map((it) => it.id)]));
    const result = await approving.run([locale, conversationId, messageId, chosen.map((it) => approvalOf(it, value(it)))], undefined, { conflict: t("over") });
    if (result.ok) {
      setOpen(new Set());
      setDrafts({});
    }
  };

  return (
    <section aria-label={t("title")} className="rounded-2xl p-4 ring-1 ring-line sm:p-5">
      <h3 className="text-[16px] font-medium">{t("title")}</h3>
      <p className="mt-0.5 text-[14px] text-muted">{waiting.length === 0 ? t("allDone") : plan.expired ? t("over") : t(waiting.length < plan.items.length ? "someDone" : "nothingYet")}</p>
      <ul className="mt-3 divide-y divide-line">
        {plan.items.map((it) => (
          <Item
            key={it.id}
            item={it}
            draft={value(it)}
            setup={setup}
            locked={plan.expired || it.status === "done"}
            busy={approving.pending}
            on={!off.has(it.id)}
            editing={open.has(it.id)}
            onToggle={() => setOff((s) => toggle(s, it.id))}
            onEdit={() => setOpen((s) => toggle(s, it.id))}
            onChange={(d) => setDrafts((all) => ({ ...all, [it.id]: d }))}
          />
        ))}
      </ul>
      {!plan.expired && waiting.length > 0 && (
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
          <p className="text-[13.5px] text-muted">{t("until", { day: format.dateTime(new Date(plan.expires_at), { dateStyle: "medium" }) })}</p>
          <Button variant="primary" disabled={chosen.length === 0} pending={approving.pending} onClick={() => void approve()}>
            {t("approve", { count: chosen.length })}
          </Button>
        </div>
      )}
    </section>
  );
}

function Item({
  item,
  draft,
  setup,
  locked,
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
  const about = item.case_number !== null ? t("case", { number: String(item.case_number), summary: item.about }) : item.about;

  return (
    <li className="flex items-start gap-3 py-3">
      {locked ? (
        <span className="mt-1 flex size-4 shrink-0 items-center justify-center" aria-hidden="true">
          {done && (
            <svg viewBox="0 0 16 16" className="size-4" fill="none" stroke="currentColor" strokeWidth="1.8">
              <path d="M3.5 8.5l3 3 6-7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          )}
        </span>
      ) : (
        <input type="checkbox" className="mt-1 size-4 shrink-0 accent-ink" aria-label={t("include", { text: draft.text })} checked={on} disabled={busy} onChange={onToggle} />
      )}
      <div className="min-w-0 flex-1">
        <p className="text-[13.5px] text-muted">
          {t(`kinds.${item.kind}`)}
          {done && <span> · {t("done")}</span>}
        </p>
        {editing && !locked ? (
          <Fields item={item} draft={draft} setup={setup} onChange={onChange} />
        ) : (
          <p className="text-[15.5px] leading-[1.5] break-words whitespace-pre-wrap">{draft.text}</p>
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
        {source && about && (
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
        <Button size="sm" variant="ghost" aria-expanded={editing} disabled={busy} onClick={onEdit}>
          {editing ? t("close") : t("change")}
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
      <Field label={t(`fields.${item.kind}`)} error={draft.text.trim() ? undefined : t("needed")}>
        {(p) =>
          item.kind === "case_note" ? (
            <Textarea {...p} rows={4} maxLength={PLAN_TEXT_MAX.case_note} value={draft.text} onChange={set("text")} />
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
