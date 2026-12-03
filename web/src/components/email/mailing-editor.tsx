"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useFormatter, useLocale, useTranslations } from "next-intl";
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
  audienceOf,
  audienceParts,
  BODY_MAX,
  createBody,
  langs,
  NAME_MAX,
  SUBJECT_MAX,
  updateBody,
  versionProblems,
  type MailingAudience,
  type MailingFormValues,
} from "@/lib/email/email";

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
  })
  .strict()
  .superRefine((v, ctx) => {
    for (const [path, code] of Object.entries(versionProblems(v))) ctx.addIssue({ code: "custom", path: [path], message: code });
  });

type List = { id: string; name: string };

type Actions = {
  create: (locale: string, body: unknown) => Promise<ActionResult<{ id: string }>>;
  update: (locale: string, id: string, body: unknown) => Promise<ActionResult>;
  test: (locale: string, id: string) => Promise<ActionResult>;
  send: (locale: string, id: string) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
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
  reach = null,
  actions,
}: {
  mailingId: string | null;
  initial: MailingFormValues;
  lists: List[];
  canSend: boolean;
  /** Whether the mail settings are set: nothing can be tested or sent until they are. */
  configured: boolean;
  /** Who the saved draft would go to now; null when it is new or could not be counted. */
  reach?: MailingAudience | null;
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
  const errors = form.formState.errors;
  const dirty = form.formState.isDirty;
  const msg = (m: string | undefined) => (m ? t(m === "required" || m === "tooLong" || m === "oneLine" ? `errors.${m}` : "errors.invalid") : undefined);

  const submit = form.handleSubmit(async (values) => {
    const body = editing ? updateBody(values, initial) : createBody(values);
    if (editing && Object.keys(body).length === 0) return form.reset(values);
    const result = await save.run([locale, body], editing ? t("saved") : t("created"));
    if (!result.ok) {
      for (const [name, problem] of Object.entries(result.fields ?? {})) {
        const field = name.replace(".", "_");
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
    <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
      <Card title={t("draftTitle")}>{editor}</Card>
      <SendPanel mailingId={mailingId} saved={initial} lists={lists} dirty={dirty} canSend={canSend} configured={configured} reach={reach} actions={actions} />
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
  reach,
  actions,
}: {
  mailingId: string;
  saved: MailingFormValues;
  lists: List[];
  dirty: boolean;
  canSend: boolean;
  configured: boolean;
  reach: MailingAudience | null;
  actions: Actions;
}) {
  const t = useTranslations("App.email.send");
  const format = useFormatter();
  const locale = useLocale();
  const router = useRouter();
  const test = useMailAction(actions.test, "test");
  const send = useMailAction(actions.send, "send");
  const remove = useMailAction(actions.remove, "delete");

  const written = langs.filter((l) => saved[`${l}_subject`].trim() && saved[`${l}_body`].trim());
  const listMissing = audienceOf(saved.list_id || null, lists).kind === "deletedList";
  const blocker = !configured ? "settings" : dirty ? "unsaved" : written.length === 0 ? "noVersion" : null;
  const sendBlocker = blocker ?? (listMissing ? "listGone" : reach?.count === 0 ? "nobody" : null);

  const audience = audienceOf(saved.list_id || null, lists);
  const who = audience.kind === "list" ? t("whoList", { list: audience.name }) : audience.kind === "everyone" ? t("whoEveryone") : t("whoDeleted");
  const consent = saved.require_opt_in ? t("consentOptIn") : t("consentNotOptedOut");

  return (
    <div className="flex flex-col gap-5">
      <Card title={t("title")} hint={t("hint")}>
        <div className="flex flex-col gap-3">
          {sendBlocker && <p className="rounded-xl bg-panel px-3.5 py-3 text-[13px] leading-[1.55] text-ink/80">{t(`blocked.${sendBlocker}`)}</p>}
          {reach && reach.count > 0 && !dirty && (
            <p className="text-[13.5px]">
              <span className="font-medium">{t("reach", { count: reach.count })}</span>{" "}
              <span className="text-muted">({format.list(audienceParts(reach).map((p) => t(`reachIn.${p.version}`, { count: p.count })))})</span>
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
                disabled={sendBlocker !== null}
                title={t("confirmTitle", { name: saved.name })}
                description={reach ? t("confirmBodyCount", { count: reach.count, who, consent }) : t("confirmBody", { who, consent })}
                confirmLabel={t("confirm")}
                onConfirm={async () => {
                  const result = await send.run([locale, mailingId], t("started"));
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
      <div className="flex justify-end">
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
