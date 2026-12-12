"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useCallback, useState, useTransition } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import {
  activityKinds,
  byDay,
  DETAILS_MAX,
  itemHref,
  mailingOutcome,
  SUMMARY_MAX,
  type Activity,
  type ActivityKind,
  type TimelineItem,
  type TimelinePage,
  type TimelineSource,
} from "@/lib/activities/activities";
import { cn } from "@/lib/cn";
import { typeName } from "@/lib/memberships/memberships";
import { fromWallClock, toWallClock } from "@/lib/posts/time";
import { dayText } from "@/lib/workspace/time-zone";

type Actions = {
  log: (locale: string, personId: string, body: unknown) => Promise<ActionResult>;
  change: (locale: string, activityId: string, body: unknown) => Promise<ActionResult>;
  remove: (locale: string, activityId: string) => Promise<ActionResult>;
  load: (locale: string, personId: string, show: unknown, cursor: string | null) => Promise<ActionResult<TimelinePage>>;
};

/**
 * Everything that happened with a person, newest first (decision 0054):
 * the calls, meetings and notes logged on their record, with their cases,
 * mailings, consent changes, conversations and memberships. Grouped by day on the
 * workspace's clock, and filtered to some kinds.
 */
export function TimelinePanel({
  personId,
  initial,
  sources,
  canWrite,
  timeZone,
  actions,
}: {
  personId: string;
  initial: TimelinePage | null;
  sources: TimelineSource[];
  canWrite: boolean;
  timeZone: string;
  actions: Actions;
}) {
  const t = useTranslations("App.person.timeline");
  const locale = useLocale();
  const [items, setItems] = useState<TimelineItem[] | null>(initial?.data ?? null);
  const [next, setNext] = useState<string | null>(initial?.page.next_cursor ?? null);
  const [show, setShow] = useState<TimelineSource[]>([]);
  const [loading, startLoading] = useTransition();
  const [editing, setEditing] = useState<Activity | "new" | null>(null);

  const load = useCallback(
    (kinds: TimelineSource[], cursor: string | null) =>
      startLoading(async () => {
        let got: ActionResult<TimelinePage>;
        try {
          got = await actions.load(locale, personId, kinds, cursor);
        } catch {
          got = { ok: false, error: "unavailable" };
        }
        if (!got.ok) {
          if (!cursor) setItems(null);
          return;
        }
        setItems((before) => (cursor && before ? [...before, ...got.data.data] : got.data.data));
        setNext(got.data.page.next_cursor ?? null);
      }),
    [actions, locale, personId],
  );
  const choose = (kinds: TimelineSource[]) => {
    setShow(kinds);
    load(kinds, null);
  };

  return (
    <div className="flex flex-col gap-4 text-[13.5px]">
      <div className="flex flex-wrap items-center gap-2">
        <div role="group" aria-label={t("filterLabel")} className="flex flex-1 flex-wrap gap-1.5">
          <Chip on={show.length === 0} onClick={() => choose([])}>
            {t("all")}
          </Chip>
          {sources.map((s) => (
            <Chip key={s} on={show.length === 1 && show[0] === s} onClick={() => choose([s])}>
              {t(`sources.${s}`)}
            </Chip>
          ))}
        </div>
        {canWrite && (
          <Button size="sm" variant="primary" onClick={() => setEditing("new")}>
            {t("log")}
          </Button>
        )}
      </div>

      {items === null ? (
        <p className="text-muted">{t("loadError")}</p>
      ) : items.length === 0 ? (
        <p className="text-muted">{show.length === 0 ? t("none") : t("noneShown")}</p>
      ) : (
        <ol className={cn("flex flex-col gap-5", loading && "opacity-60")} aria-busy={loading || undefined}>
          {byDay(items, timeZone).map((group) => (
            <li key={group.day}>
              <Day day={group.day} />
              <ul className="mt-2 flex flex-col divide-y divide-line">
                {group.items.map((item) => (
                  <Row key={`${item.kind}-${item.id}`} item={item} timeZone={timeZone} onEdit={setEditing} remove={actions.remove} onChanged={() => load(show, null)} />
                ))}
              </ul>
            </li>
          ))}
        </ol>
      )}
      {next && items && (
        <div>
          <Button size="sm" pending={loading} onClick={() => load(show, next)}>
            {t("more")}
          </Button>
        </div>
      )}

      <Dialog open={editing !== null} onOpenChange={(open) => !open && setEditing(null)} title={editing === "new" ? t("logTitle") : t("editTitle")} className="max-w-lg">
        {editing !== null && (
          <ActivityForm
            personId={personId}
            activity={editing === "new" ? null : editing}
            timeZone={timeZone}
            actions={actions}
            onDone={() => {
              setEditing(null);
              load(show, null);
            }}
          />
        )}
      </Dialog>
    </div>
  );
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        "h-7 rounded-full px-3 text-[12.5px] font-medium ring-1 ring-line",
        on ? "bg-ink text-white ring-ink" : "text-ink/75 hover:bg-panel",
      )}
    >
      {children}
    </button>
  );
}

function Day({ day }: { day: string }) {
  const format = useFormatter();
  // The day is already on the workspace's clock; noon UTC keeps it there.
  return <h3 className="text-[12.5px] font-medium text-muted">{format.dateTime(new Date(`${day}T12:00:00Z`), { dateStyle: "full", timeZone: "UTC" })}</h3>;
}

function Row({
  item,
  timeZone,
  onEdit,
  remove,
  onChanged,
}: {
  item: TimelineItem;
  timeZone: string;
  onEdit: (a: Activity) => void;
  remove: Actions["remove"];
  onChanged: () => void;
}) {
  const t = useTranslations("App.person.timeline");
  const tc = useTranslations("App.consent");
  const tm = useTranslations("App.memberships");
  const te = useTranslations("App.events.status");
  const format = useFormatter();
  const locale = useLocale();
  const del = useAction(remove);
  const href = itemHref(item);
  const time = format.dateTime(new Date(item.at), { timeStyle: "short", timeZone });
  const who = item.by ? item.by.display_name || t("formerMember") : null;

  let label: string;
  let text: React.ReactNode;
  switch (item.kind) {
    case "activity":
      label = t(`kinds.${item.activity!.kind}`);
      text = item.activity!.summary;
      break;
    case "case_opened":
    case "case_closed":
    case "case_reopened":
      label = t(`items.${item.kind}`, { number: item.case!.number });
      text = item.case!.summary;
      break;
    case "mailing_sent":
      label = t("items.mailing_sent");
      text = `${item.mailing!.name} · ${t(`outcomes.${mailingOutcome(item.mailing!)}`)}`;
      break;
    case "consent_changed":
      label = t("items.consent_changed");
      text = `${tc(`channels.${item.consent!.channel}`)}: ${tc(`statuses.${item.consent!.status}`)} · ${tc(`sources.${item.consent!.source}`)}`;
      break;
    case "membership_started":
    case "membership_renewed":
    case "membership_cancelled": {
      const m = item.membership!;
      label = t(`items.${item.kind}`);
      text = [
        typeName(m, locale),
        m.ends_on && t("membershipUntil", { date: dayText(format, m.ends_on) }),
        m.paid_by && tm(`paidBy.${m.paid_by}`),
      ]
        .filter(Boolean)
        .join(" · ");
      break;
    }
    case "petition_signed": {
      const p = item.petition!;
      label = t("items.petition_signed");
      text = (locale === "fr" ? (p.title_fr ?? p.title_en) : (p.title_en ?? p.title_fr)) ?? "";
      break;
    }
    case "event_rsvp": {
      const e = item.event!;
      label = t("items.event_rsvp");
      text = `${(locale === "fr" ? (e.title_fr ?? e.title_en) : (e.title_en ?? e.title_fr)) ?? ""} · ${te(e.status)}`;
      break;
    }
    default:
      label = t("items.conversation", { platform: t(`platforms.${item.conversation!.platform}`) });
      text = item.conversation!.account_name;
  }

  return (
    <li className="flex gap-3 py-2.5 first:pt-0 last:pb-0">
      <span className="w-16 shrink-0 pt-px text-[12.5px] tabular-nums text-muted">{time}</span>
      <div className="min-w-0 flex-1">
        <p>
          <span className="font-medium">{label}</span>
          <span className="text-muted"> · </span>
          {href ? (
            <Link href={href} className="underline-offset-2 hover:underline">
              {text}
            </Link>
          ) : (
            <span>{text}</span>
          )}
        </p>
        {item.activity?.details && <p className="mt-1 line-clamp-4 whitespace-pre-line text-ink/80">{item.activity.details}</p>}
        {who && <p className="mt-0.5 text-[12.5px] text-muted">{t("by", { name: who })}</p>}
      </div>
      {item.activity?.editable && (
        <div className="flex shrink-0 items-start gap-1">
          <Button size="sm" variant="ghost" onClick={() => onEdit(item.activity!)} aria-label={t("editLabel", { summary: item.activity.summary })}>
            {t("edit")}
          </Button>
          <ConfirmButton
            variant="danger-ghost"
            danger
            title={t("deleteTitle")}
            description={t("deleteBody")}
            confirmLabel={t("delete")}
            onConfirm={async () => {
              const got = await del.run([locale, item.activity!.id], t("deleted"));
              if (got.ok) onChanged();
              return got.ok;
            }}
          >
            {t("delete")}
          </ConfirmButton>
        </div>
      )}
    </li>
  );
}

function ActivityForm({
  personId,
  activity,
  timeZone,
  actions,
  onDone,
}: {
  personId: string;
  activity: Activity | null;
  timeZone: string;
  actions: Actions;
  onDone: () => void;
}) {
  const t = useTranslations("App.person.timeline");
  const locale = useLocale();
  const log = useAction(actions.log);
  const change = useAction(actions.change);
  const start = toWallClock(activity?.occurred_at ?? new Date().toISOString(), timeZone) ?? { date: "", time: "" };
  const [kind, setKind] = useState<ActivityKind>(activity?.kind ?? "call");
  const [summary, setSummary] = useState(activity?.summary ?? "");
  const [details, setDetails] = useState(activity?.details ?? "");
  const [date, setDate] = useState(start.date);
  const [time, setTime] = useState(start.time);
  const [problem, setProblem] = useState<"summary" | "when" | null>(null);
  const today = toWallClock(new Date().toISOString(), timeZone)?.date;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={async (e) => {
        e.preventDefault();
        const at = fromWallClock({ date, time }, timeZone);
        if (!summary.trim() || /[\r\n]/.test(summary)) return setProblem("summary");
        if (!at || Date.parse(at) > Date.now() + 5 * 60_000) return setProblem("when");
        setProblem(null);
        const body = { kind, summary: summary.trim(), details, occurred_at: at };
        const got = activity
          ? await change.run([locale, activity.id, body], t("changed"))
          : await log.run([locale, personId, body], t("logged"));
        if (got.ok) onDone();
        else if (!got.ok && got.fields?.occurred_at) setProblem("when");
        else if (!got.ok && got.fields?.summary) setProblem("summary");
      }}
    >
      <Field label={t("kind")}>
        {(p) => (
          <Select {...p} value={kind} onChange={(e) => setKind(e.target.value as ActivityKind)}>
            {activityKinds.map((k) => (
              <option key={k} value={k}>
                {t(`kinds.${k}`)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t("summary")} hint={t("summaryHint")} error={problem === "summary" ? t("summaryProblem") : undefined}>
        {(p) => <Input {...p} value={summary} onChange={(e) => setSummary(e.target.value)} maxLength={SUMMARY_MAX} autoComplete="off" required />}
      </Field>
      <Field label={t("details")} hint={t("detailsHint")}>
        {(p) => <Textarea {...p} value={details} onChange={(e) => setDetails(e.target.value)} maxLength={DETAILS_MAX} rows={4} />}
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label={t("date")} error={problem === "when" ? t("whenProblem") : undefined}>
          {(p) => <Input {...p} type="date" value={date} max={today} onChange={(e) => setDate(e.target.value)} required />}
        </Field>
        <Field label={t("time")}>{(p) => <Input {...p} type="time" value={time} onChange={(e) => setTime(e.target.value)} required />}</Field>
      </div>
      <div className="flex justify-end gap-2">
        <Button type="submit" variant="primary" pending={log.pending || change.pending}>
          {activity ? t("save") : t("logSave")}
        </Button>
      </div>
    </form>
  );
}
