"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useEffect, useState } from "react";
import { useForm, useWatch, type Path } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import {
  audienceKey,
  audienceOf,
  audienceParts,
  BODY_MAX,
  createBody,
  formFieldOf,
  langs,
  NAME_MAX,
  scheduleBlocker,
  sendBlocker,
  SUBJECT_MAX,
  TEST_SHARES,
  TEST_WAITS,
  testBlocker,
  testProblems,
  updateBody,
  versionOf,
  versionProblems,
  writtenIn,
  type MailingAudience,
  type MailingFormValues,
  type Reach,
  type ScheduleFailure,
} from "@/lib/email/email";
import { postTimeFormat } from "@/lib/posts/time";

import { ScheduleButton } from "./schedule-button";
import { SaveAsTemplateButton } from "./template-actions";
import { useMailAction } from "./use-mail-action";

const schema = z
  .object({
    name: z.string().trim().min(1, "required").max(NAME_MAX, "tooLong"),
    en_subject: z.string().max(SUBJECT_MAX, "tooLong").refine((s) => !/[\r\n]/.test(s), "oneLine"),
    en_body: z.string().max(BODY_MAX, "tooLong"),
    fr_subject: z.string().max(SUBJECT_MAX, "tooLong").refine((s) => !/[\r\n]/.test(s), "oneLine"),
    fr_body: z.string().max(BODY_MAX, "tooLong"),
    list_id: z.string(),
    require_opt_in: z.boolean(),
    test_on: z.boolean(),
    en_subject_b: z
      .string()
      .max(SUBJECT_MAX, "tooLong")
      .refine((s) => !/[\r\n]/.test(s), "oneLine"),
    fr_subject_b: z
      .string()
      .max(SUBJECT_MAX, "tooLong")
      .refine((s) => !/[\r\n]/.test(s), "oneLine"),
    test_share: z.string(),
    test_wait: z.string(),
  })
  .strict()
  .superRefine((v, ctx) => {
    for (const [path, code] of Object.entries({
      ...versionProblems(v),
      ...testProblems(v),
    }))
      ctx.addIssue({ code: "custom", path: [path], message: code });
  });

const formMessages = ["required", "tooLong", "oneLine", "requiredB", "sameAsA", "writeFirst"] as const;
const isFormMessage = (m: string): m is (typeof formMessages)[number] => (formMessages as readonly string[]).includes(m);

type List = { id: string; name: string };

type Actions = {
  create: (locale: string, body: unknown) => Promise<ActionResult<{ id: string }>>;
  update: (locale: string, id: string, body: unknown) => Promise<ActionResult>;
  test: (locale: string, id: string) => Promise<ActionResult>;
  /** True when the mailing went for review instead of out (decision 0067). */
  send: (locale: string, id: string) => Promise<ActionResult<boolean>>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  /** Who the saved draft would go to now (decision 0031). */
  count: (locale: string, id: string) => Promise<ActionResult<MailingAudience>>;
  /** Saves the saved draft's text as a new template (decision 0050). */
  saveAsTemplate: (locale: string, id: string, name: unknown) => Promise<ActionResult<{ id: string }>>;
  /** Sends the saved draft later (decision 0058), or moves it. */
  schedule: (locale: string, id: string, sendAt: unknown) => Promise<ActionResult>;
  unschedule: (locale: string, id: string) => Promise<ActionResult>;
};

/** When a mailing is to go out, and why its last schedule failed. */
export type Scheduling = {
  /** The workspace's time zone, and its name as the page words it. */
  timeZone: string;
  zoneLabel: string;
  /** Its time while scheduled, else null. */
  at: string | null;
  failure: ScheduleFailure | null;
  /** The note Writ's reviewer left when refusing it, on a draft (decision 0067). */
  refusal: string | null;
};

/**
 * Writing a mailing: a new draft (mailingId null), or a draft being
 * edited, with sending a test, sending it (owners and admins) and deleting
 * it beside. A draft is tested and sent as saved, so both wait for
 * unsaved changes to be saved.
 */
export function MailingEditor({
  mailingId,
  initial,
  lists,
  canSend,
  configured,
  clicksCounted,
  scheduling,
  actions,
}: {
  mailingId: string | null;
  initial: MailingFormValues;
  lists: List[];
  canSend: boolean;
  /** Whether the mail settings are set: nothing can be tested or sent until they are. */
  configured: boolean;
  /** Whether this server counts clicks: then a subject test's winner is chosen by them (decision 0061). */
  clicksCounted: boolean;
  scheduling: Scheduling;
  actions: Actions;
}) {
  const t = useTranslations("App.email.form");
  const locale = useLocale();
  const router = useRouter();
  const editing = mailingId !== null;
  const save = useMailAction(
    async (l: string, body: unknown) =>
      editing ? actions.update(l, mailingId, body).then((r) => (r.ok ? { ok: true as const, data: { id: mailingId } } : r)) : actions.create(l, body),
    "save",
  );
  const form = useForm<MailingFormValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const optIn = useWatch({ control: form.control, name: "require_opt_in" });
  const testOn = useWatch({ control: form.control, name: "test_on" });
  const [enSubject, enBody, frSubject, frBody] = useWatch({
    control: form.control,
    name: ["en_subject", "en_body", "fr_subject", "fr_body"],
  });
  // Subject B is asked for in each language being written, as typed now.
  // Decided as the form's checks decide it (versionOf), so a field with an error is always shown.
  const typed = { en_subject: enSubject, en_body: enBody, fr_subject: frSubject, fr_body: frBody };
  const testLangs = langs.filter((l) => versionOf(typed, l) !== null);
  const errors = form.formState.errors;
  const dirty = form.formState.isDirty;
  const msg = (m: string | undefined) => (m ? t(isFormMessage(m) ? `errors.${m}` : "errors.invalid") : undefined);

  const submit = form.handleSubmit(async (values) => {
    const body = editing ? updateBody(values, initial) : createBody(values);
    if (editing && Object.keys(body).length === 0) return form.reset(values);
    const result = await save.run([locale, body], editing ? t("saved") : t("created"));
    if (!result.ok) {
      for (const [name, problem] of Object.entries(result.fields ?? {})) {
        const field = formFieldOf(name);
        if (field in values) form.setError(field as Path<MailingFormValues>, { message: problem });
      }
      return;
    }
    if (editing) form.reset(values);
    else router.push(`/app/email/${result.data.id}`);
  });

  const listMissing = initial.list_id !== "" && !lists.some((l) => l.id === initial.list_id);

  const editor = (
    <form onSubmit={submit} noValidate className="flex flex-col gap-6">
      <Field label={t("name")} hint={t("nameHint")} error={msg(errors.name?.message)}>
        {(ids) => <Input maxLength={NAME_MAX} autoComplete="off" {...ids} {...form.register("name")} />}
      </Field>

      {langs.map((l) => (
        <fieldset key={l} className="flex flex-col gap-4">
          <legend className="mb-1 text-[13px] font-semibold">{t(`version.${l}`)}</legend>
          <p className="-mt-2 text-[12.5px] text-muted">{t("versionHint")}</p>
          <Field label={t("subject")} error={msg(errors[`${l}_subject`]?.message)}>
            {(ids) => <Input maxLength={SUBJECT_MAX} autoComplete="off" lang={l} {...ids} {...form.register(`${l}_subject`)} />}
          </Field>
          <Field label={t("body")} hint={t("bodyHint")} error={msg(errors[`${l}_body`]?.message)}>
            {(ids) => <Textarea rows={10} maxLength={BODY_MAX} lang={l} {...ids} {...form.register(`${l}_body`)} />}
          </Field>
        </fieldset>
      ))}

      <fieldset className="flex flex-col gap-4">
        <legend className="mb-1 text-[13px] font-semibold">{t("whoTitle")}</legend>
        <Field label={t("audience")} hint={t("audienceHint")} error={msg(errors.list_id?.message)}>
          {(ids) => (
            <Select {...ids} {...form.register("list_id")}>
              <option value="">{t("everyone")}</option>
              {lists.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.name}
                </option>
              ))}
              {listMissing && <option value={initial.list_id}>{t("deletedList")}</option>}
            </Select>
          )}
        </Field>
        <div className="flex flex-col gap-2">
          <label className="flex cursor-pointer items-start gap-2.5 text-[13.5px]">
            <input type="checkbox" className="mt-0.5 accent-ink" {...form.register("require_opt_in")} />
            <span>
              <span className="font-medium">{t("optIn")}</span>
              <span className="mt-0.5 block text-[12.5px] leading-[1.5] text-muted">{t("optInHint")}</span>
            </span>
          </label>
          {!optIn && (
            <p role="note" className="rounded-xl bg-warning/10 px-3.5 py-3 text-[13px] leading-[1.55] text-ink/85">
              {t("optInOff")}
            </p>
          )}
        </div>
      </fieldset>

      <fieldset className="flex flex-col gap-4">
        <legend className="mb-1 text-[13px] font-semibold">{t("abTest.title")}</legend>
        <label className="flex cursor-pointer items-start gap-2.5 text-[13.5px]">
          <input type="checkbox" className="mt-0.5 accent-ink" {...form.register("test_on")} />
          <span>
            <span className="font-medium">{t("abTest.on")}</span>
            <span className="mt-0.5 block text-[12.5px] leading-[1.5] text-muted">{t("abTest.onHint")}</span>
          </span>
        </label>
        {errors.test_on?.message && (
          <p role="alert" className="text-[12.5px] text-bad">
            {msg(errors.test_on.message)}
          </p>
        )}
        {testOn && (
          <>
            {testLangs.map((l) => (
              <Field key={l} label={t(`abTest.subjectB.${l}`)} error={msg(errors[`${l}_subject_b`]?.message)}>
                {(ids) => <Input maxLength={SUBJECT_MAX} autoComplete="off" lang={l} {...ids} {...form.register(`${l}_subject_b`)} />}
              </Field>
            ))}
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("abTest.share")} hint={t("abTest.shareHint")} error={msg(errors.test_share?.message)}>
                {(ids) => (
                  <Select {...ids} {...form.register("test_share")}>
                    {TEST_SHARES.map((n) => (
                      <option key={n} value={String(n)}>
                        {t("abTest.shareOption", {
                          percent: n,
                          rest: 100 - 2 * n,
                        })}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
              <Field label={t("abTest.wait")} error={msg(errors.test_wait?.message)}>
                {(ids) => (
                  <Select {...ids} {...form.register("test_wait")}>
                    {TEST_WAITS.map((n) => (
                      <option key={n} value={String(n)}>
                        {t("abTest.waitOption", { hours: n })}
                      </option>
                    ))}
                  </Select>
                )}
              </Field>
            </div>
            <p className="rounded-xl bg-panel px-3.5 py-3 text-[13px] leading-[1.55] text-ink/80">
              {clicksCounted ? t("abTest.howClicks") : t("abTest.howChosen")}
            </p>
          </>
        )}
      </fieldset>

      {scheduling.at && dirty && (
        <p role="note" className="rounded-xl bg-warning/10 px-3.5 py-3 text-[13px] leading-[1.55] text-ink/85">
          {t("unschedulesOnSave")}
        </p>
      )}
      <div className="flex justify-end gap-2">
        {!editing && <Button onClick={() => router.push("/app/email")}>{t("cancel")}</Button>}
        <Button type="submit" variant={editing && !dirty && canSend ? "secondary" : "primary"} pending={save.pending} disabled={editing && !dirty}>
          {editing ? t("save") : t("create")}
        </Button>
      </div>
    </form>
  );

  if (!editing) return <Card>{editor}</Card>;

  return (
    <div className="flex flex-col gap-5">
      {scheduling.refusal && (
        <div role="note" className="rounded-[20px] bg-warning/10 px-5 py-4 text-[13.5px] leading-[1.55]">
          <p className="font-semibold">{t("refused.title")}</p>
          <p className="mt-0.5 text-ink/80">{t("refused.body")}</p>
          <p className="mt-1 whitespace-pre-line text-ink/80">{scheduling.refusal}</p>
          <p className="mt-1 text-ink/80">{t("refused.after")}</p>
        </div>
      )}
      {scheduling.failure && (
        <div role="note" className="rounded-[20px] bg-warning/10 px-5 py-4 text-[13.5px] leading-[1.55]">
          <p className="font-semibold">{t("failed.title")}</p>
          <p className="mt-0.5 text-ink/80">{t(`failed.${scheduling.failure}`)}</p>
        </div>
      )}
      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <Card title={t("draftTitle")}>{editor}</Card>
        <SendPanel
          mailingId={mailingId}
          saved={initial}
          lists={lists}
          dirty={dirty}
          canSend={canSend}
          configured={configured}
          scheduling={scheduling}
          actions={actions}
        />
      </div>
    </div>
  );
}

function SendPanel({
  mailingId,
  saved,
  lists,
  dirty,
  canSend,
  configured,
  scheduling,
  actions,
}: {
  mailingId: string;
  saved: MailingFormValues;
  lists: List[];
  dirty: boolean;
  canSend: boolean;
  configured: boolean;
  scheduling: Scheduling;
  actions: Actions;
}) {
  const t = useTranslations("App.email.send");
  const format = useFormatter();
  const locale = useLocale();
  const router = useRouter();
  const test = useMailAction(actions.test, "test");
  const send = useMailAction(actions.send, "send");
  const remove = useMailAction(actions.remove, "delete");
  const unschedule = useMailAction(actions.unschedule, "unschedule");
  const ts = useTranslations("App.email.schedule");

  const listMissing = audienceOf(saved.list_id || null, lists).kind === "deletedList";
  const reach = useReach(actions.count, locale, mailingId, audienceKey(saved), !listMissing);
  const draft = { configured, dirty, written: writtenIn(saved).length };
  const blocker = testBlocker(draft);
  const scheduleBlocked = scheduleBlocker({ ...draft, listMissing, testOn: saved.test_on, reach: reach.reach });
  const sendBlocked = sendBlocker({
    ...draft,
    listMissing,
    requireOptIn: saved.require_opt_in,
    reach: reach.reach,
    testOn: saved.test_on,
  });
  const notice = sendBlocked === "counting" || sendBlocked === "countFailed" ? null : sendBlocked;
  const known = reach.reach.state === "known" ? reach.reach.audience : null;

  const audience = audienceOf(saved.list_id || null, lists);
  const who = audience.kind === "list" ? t("whoList", { list: audience.name }) : audience.kind === "everyone" ? t("whoEveryone") : t("whoDeleted");
  const consent = saved.require_opt_in ? t("consentOptIn") : t("consentNotOptedOut");

  return (
    <div className="flex flex-col gap-5">
      <Card title={t("title")} hint={t("hint")}>
        <div className="flex flex-col gap-3">
          {notice && <p className="rounded-xl bg-panel px-3.5 py-3 text-[13px] leading-[1.55] text-ink/80">{t(`blocked.${notice}`)}</p>}
          {!listMissing && !dirty && (
            <p className="text-[13.5px]" aria-live="polite">
              {reach.reach.state === "counting" && <span className="text-muted">{t("counting")}</span>}
              {reach.reach.state === "failed" && (
                <>
                  <span className="text-muted">{t("countFailed")}</span>{" "}
                  <button type="button" className="font-medium underline underline-offset-2 hover:text-ink" onClick={reach.retry}>
                    {t("countRetry")}
                  </button>
                </>
              )}
              {known && known.count > 0 && (
                <>
                  <span className="font-medium">{t("reach", { count: known.count })}</span>{" "}
                  <span className="text-muted">({format.list(audienceParts(known).map((p) => t(`reachIn.${p.version}`, { count: p.count })))})</span>
                </>
              )}
            </p>
          )}
          {!listMissing && !dirty && saved.test_on && known && known.test_group !== null && known.count > 0 && (
            <p className="text-[13px] leading-[1.55] text-muted">
              {t("testGroups", {
                group: known.test_group,
                rest: Math.max(0, known.count - 2 * known.test_group),
              })}
            </p>
          )}
          <div className="flex flex-col gap-1.5">
            <Button pending={test.pending} disabled={blocker !== null} onClick={() => void test.run([locale, mailingId], t("testSent"))}>
              {t("test")}
            </Button>
            <p className="text-[12.5px] text-muted">{t("testHint")}</p>
          </div>
          {canSend ? (
            <div className="flex flex-col gap-1.5">
              <ConfirmButton
                size="md"
                variant="primary"
                disabled={sendBlocked !== null}
                title={t("confirmTitle", { name: saved.name })}
                description={
                  (known
                    ? t("confirmBodyCount", {
                        count: known.count,
                        who,
                        consent,
                      })
                    : t("confirmBody", { who, consent })) + (saved.test_on ? ` ${t("confirmTest", { hours: Number(saved.test_wait) })}` : "")
                }
                confirmLabel={t("confirm")}
                onConfirm={async () => {
                  const result = await send.run([locale, mailingId]);
                  if (result.ok) toast.success(result.data ? t("inReview") : t("started"));
                  return result.ok;
                }}
              >
                {t("send")}
              </ConfirmButton>
              <p className="text-[12.5px] text-muted">{t("sendHint", { who, consent })}</p>
            </div>
          ) : (
            <p className="text-[12.5px] text-muted">{t("askToSend")}</p>
          )}
        </div>
      </Card>
      <Card title={ts("cardTitle")} hint={scheduling.at ? undefined : ts("hint")}>
        <div className="flex flex-col gap-3">
          {scheduling.at && (
            <p className="text-[13.5px]">
              <span className="font-medium">{ts("scheduledFor", { date: format.dateTime(new Date(scheduling.at), postTimeFormat(scheduling.timeZone)) })}</span>
            </p>
          )}
          {canSend ? (
            <div className="flex flex-wrap gap-2">
              <ScheduleButton
                mailingId={mailingId}
                timeZone={scheduling.timeZone}
                zoneLabel={scheduling.zoneLabel}
                current={scheduling.at}
                disabled={scheduleBlocked !== null}
                schedule={actions.schedule}
              >
                {scheduling.at ? ts("move") : ts("open")}
              </ScheduleButton>
              {scheduling.at && (
                <Button pending={unschedule.pending} onClick={() => void unschedule.run([locale, mailingId], ts("unscheduled"))}>
                  {ts("unschedule")}
                </Button>
              )}
            </div>
          ) : (
            <p className="text-[12.5px] text-muted">{scheduling.at ? ts("askToChange") : ts("askToSchedule")}</p>
          )}
          {canSend && scheduleBlocked && !scheduling.at && <p className="text-[12.5px] text-muted">{t(`blocked.${scheduleBlocked}`)}</p>}
        </div>
      </Card>
      <div className="flex items-center justify-between gap-2">
        <SaveAsTemplateButton mailingId={mailingId} name={saved.name} disabled={dirty || draft.written === 0} save={actions.saveAsTemplate} />
        <ConfirmButton
          variant="danger-ghost"
          danger
          title={t("deleteTitle", { name: saved.name })}
          description={t("deleteBody")}
          confirmLabel={t("delete")}
          onConfirm={async () => {
            const result = await remove.run([locale, mailingId]);
            if (!result.ok) return false;
            toast.success(t("deleted"));
            router.push("/app/email");
            return true;
          }}
        >
          {t("delete")}
        </ConfirmButton>
      </div>
    </div>
  );
}

/**
 * Counts who the saved draft would go to, after the page has rendered
 * (decision 0031): again whenever key (what decides the audience)
 * changes, and when retry is called after a failure. Not at all when
 * enabled is false (its list was deleted: the API would refuse).
 */
function useReach(count: Actions["count"], locale: string, mailingId: string, key: string, enabled: boolean): { reach: Reach; retry: () => void } {
  const [attempt, setAttempt] = useState(0);
  // The result carries what it was counted for, so a newer key or a retry
  // reads as "counting" until its own answer comes.
  const [result, setResult] = useState<{ for: string; reach: Reach } | null>(null);
  const asked = `${key}#${attempt}`;
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    count(locale, mailingId).then(
      (r) => live && setResult({ for: asked, reach: r.ok ? { state: "known", audience: r.data } : { state: "failed" } }),
      () => live && setResult({ for: asked, reach: { state: "failed" } }),
    );
    return () => {
      live = false;
    };
  }, [count, locale, mailingId, asked, enabled]);
  const reach: Reach = result && result.for === asked ? result.reach : { state: "counting" };
  return { reach, retry: () => setAttempt((a) => a + 1) };
}
