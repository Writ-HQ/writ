"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { fullName } from "@/lib/people/people";
import { createBody, dueState, formValues, NOTES_MAX, TITLE_MAX, titleOk, updateBody, type Task, type TaskFormValues } from "@/lib/tasks/tasks";

export type TaskActions = {
  add: (locale: string, body: unknown) => Promise<ActionResult>;
  change: (locale: string, taskId: string, body: unknown) => Promise<ActionResult>;
  remove: (locale: string, taskId: string) => Promise<ActionResult>;
};

/**
 * A list of tasks (decision 0055): tick one off, change it or delete it,
 * and add one. The page around it reads the list again after a change.
 * `personId` makes new tasks about that person and leaves their name out.
 */
export function TaskList({
  tasks,
  team,
  me,
  today,
  canWrite,
  personId,
  empty,
  actions,
}: {
  tasks: Task[];
  /** Whom a task can be for. */
  team: { id: string; name: string }[];
  /** The signed-in user's id: new tasks are theirs unless another is chosen. */
  me: string;
  /** Today on the workspace's clock, YYYY-MM-DD. */
  today: string;
  canWrite: boolean;
  personId?: string;
  empty: string;
  actions: TaskActions;
}) {
  const t = useTranslations("App.tasks");
  const router = useRouter();
  const [editing, setEditing] = useState<Task | "new" | null>(null);

  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      {canWrite && (
        <div className="flex justify-end">
          <Button size="sm" variant="primary" onClick={() => setEditing("new")}>
            {t("add")}
          </Button>
        </div>
      )}
      {tasks.length === 0 ? (
        <p className="text-muted">{empty}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {tasks.map((task) => (
            <Row key={task.id} task={task} today={today} canWrite={canWrite} showPerson={!personId} onEdit={setEditing} actions={actions} onChanged={() => router.refresh()} />
          ))}
        </ul>
      )}
      <Dialog open={editing !== null} onOpenChange={(open) => !open && setEditing(null)} title={editing === "new" ? t("addTitle") : t("editTitle")} className="max-w-lg">
        {editing !== null && (
          <TaskForm
            task={editing === "new" ? null : editing}
            team={team}
            me={me}
            personId={personId}
            actions={actions}
            onDone={() => {
              setEditing(null);
              router.refresh();
            }}
          />
        )}
      </Dialog>
    </div>
  );
}

function Row({
  task,
  today,
  canWrite,
  showPerson,
  onEdit,
  actions,
  onChanged,
}: {
  task: Task;
  today: string;
  canWrite: boolean;
  showPerson: boolean;
  onEdit: (task: Task) => void;
  actions: TaskActions;
  onChanged: () => void;
}) {
  const t = useTranslations("App.tasks");
  const format = useFormatter();
  const locale = useLocale();
  const change = useAction(actions.change);
  const del = useAction(actions.remove);
  const state = dueState(task, today);
  // A due day is already on the workspace's clock; noon UTC keeps it there.
  const due = task.due_on ? format.dateTime(new Date(`${task.due_on}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" }) : null;
  const person = task.person;

  return (
    <li className="flex items-start gap-3 py-2.5 first:pt-0 last:pb-0">
      <input
        type="checkbox"
        className="mt-1 size-4 shrink-0 cursor-pointer accent-ink disabled:cursor-default"
        checked={task.done}
        disabled={!canWrite || change.pending}
        aria-label={task.done ? t("reopenLabel", { title: task.title }) : t("doneLabel", { title: task.title })}
        onChange={async (e) => {
          const got = await change.run([locale, task.id, { done: e.target.checked }], e.target.checked ? t("doneToast") : t("reopenedToast"));
          if (got.ok) onChanged();
        }}
      />
      <div className="min-w-0 flex-1">
        <p className={cn("font-medium", task.done && "text-muted line-through")}>{task.title}</p>
        {task.notes && <p className="mt-0.5 line-clamp-2 whitespace-pre-line text-ink/70">{task.notes}</p>}
        <p className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-[12.5px] text-muted">
          {due && (
            <span className={cn(state === "overdue" && "font-medium text-bad", state === "today" && "font-medium text-ink")}>
              {state === "overdue" ? t("overdue", { date: due }) : state === "today" ? t("dueToday") : t("due", { date: due })}
            </span>
          )}
          <span>{task.assignee ? t("for", { name: task.assignee.display_name || t("formerMember") }) : t("forNoOne")}</span>
          {showPerson && person && (
            <span>
              {person.deleted ? (
                <span className="line-through">{t("deletedPerson")}</span>
              ) : (
                <Link href={`/app/contacts/${person.id}`} className="underline-offset-2 hover:text-ink hover:underline">
                  {fullName(person) ?? t("unnamed")}
                </Link>
              )}
            </span>
          )}
          {task.done && task.done_by && <span>{t("doneBy", { name: task.done_by.display_name || t("formerMember") })}</span>}
        </p>
      </div>
      {canWrite && (
        <div className="flex shrink-0 items-start gap-1">
          <Button size="sm" variant="ghost" onClick={() => onEdit(task)} aria-label={t("editLabel", { title: task.title })}>
            {t("edit")}
          </Button>
          <ConfirmButton
            variant="danger-ghost"
            danger
            title={t("deleteTitle")}
            description={t("deleteBody")}
            confirmLabel={t("delete")}
            onConfirm={async () => {
              const got = await del.run([locale, task.id], t("deleted"));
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

function TaskForm({
  task,
  team,
  me,
  personId,
  actions,
  onDone,
}: {
  task: Task | null;
  team: { id: string; name: string }[];
  me: string;
  personId?: string;
  actions: TaskActions;
  onDone: () => void;
}) {
  const t = useTranslations("App.tasks");
  const locale = useLocale();
  const add = useAction(actions.add);
  const change = useAction(actions.change);
  const [values, setValues] = useState<TaskFormValues>(formValues(task, { assignee_id: me, person_id: personId ?? "" }));
  const [problem, setProblem] = useState<"title" | "assignee_id" | "due_on" | null>(null);
  const set = (key: keyof TaskFormValues) => (e: { target: { value: string } }) => setValues((v) => ({ ...v, [key]: e.target.value }));
  // A former member stays on the list until someone else is chosen.
  const choices = task?.assignee && !team.some((m) => m.id === task.assignee!.id) ? [...team, { id: task.assignee.id, name: task.assignee.display_name || t("formerMember") }] : team;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={async (e) => {
        e.preventDefault();
        if (!titleOk(values.title)) return setProblem("title");
        setProblem(null);
        const got = task ? await change.run([locale, task.id, updateBody(task, values)], t("changed")) : await add.run([locale, createBody(values)], t("added"));
        if (got.ok) return onDone();
        const fields = got.fields ?? {};
        setProblem(fields.title ? "title" : fields.assignee_id ? "assignee_id" : fields.due_on ? "due_on" : null);
      }}
    >
      <Field label={t("title")} error={problem === "title" ? t("titleProblem") : undefined}>
        {(p) => <Input {...p} value={values.title} onChange={set("title")} maxLength={TITLE_MAX} autoComplete="off" required />}
      </Field>
      <Field label={t("notes")} hint={t("notesHint")}>
        {(p) => <Textarea {...p} value={values.notes} onChange={set("notes")} maxLength={NOTES_MAX} rows={3} />}
      </Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label={t("assignee")} error={problem === "assignee_id" ? t("assigneeProblem") : undefined}>
          {(p) => (
            <Select {...p} value={values.assignee_id} onChange={set("assignee_id")}>
              {/* A new task is someone's; one already made can go back to no one. */}
              {task && <option value="">{t("noOne")}</option>}
              {!choices.some((m) => m.id === me) && <option value={me}>{t("me")}</option>}
              {choices.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.id === me ? t("me") : m.name}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label={t("dueOn")} error={problem === "due_on" ? t("dueProblem") : undefined}>
          {(p) => <Input {...p} type="date" value={values.due_on} min="2000-01-01" max="2999-12-31" onChange={set("due_on")} />}
        </Field>
      </div>
      <div className="flex justify-end gap-2">
        <Button type="submit" variant="primary" pending={add.pending || change.pending}>
          {task ? t("save") : t("addSave")}
        </Button>
      </div>
    </form>
  );
}
