"use client";

import { useFormatter, useLocale, useTimeZone, useTranslations } from "next-intl";
import { useForm, useWatch } from "react-hook-form";

import { Button } from "@/components/app/button";
import { Field, Input, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import { checkForm, createBody, MAX_LINK, MAX_TEXT, updateBody, type PostFormValues, type PostProblem, type SocialAccount } from "@/lib/posts/posts";
import { fromWallClock, postTimeFormat, toWallClock } from "@/lib/posts/time";
import { DEFAULT_TIME_ZONE } from "@/lib/workspace/time-zone";

import { PlatformMark } from "./status";

/**
 * A post's words, Page and time, for writing one or changing one. Times
 * are typed on Eastern time's clock and sent to the API in UTC. An edit
 * sends only what changed, and empties fields with `clear`.
 */
export function PostForm({
  postId,
  initial,
  accounts,
  wasApproved,
  create,
  update,
}: {
  /** The post being changed; null when writing a new one. */
  postId: string | null;
  initial: PostFormValues;
  /** Every account, so Instagram can be shown and explained; only connected Facebook Pages can be chosen. */
  accounts: SocialAccount[];
  /** The post is waiting for approval or scheduled: changing it sends it back to draft. */
  wasApproved?: boolean;
  create?: (locale: string, body: unknown) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, postId: string, body: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.postForm");
  const locale = useLocale();
  const format = useFormatter();
  // The workspace's clock, which the app layout gives every client component.
  const zone = useTimeZone() ?? DEFAULT_TIME_ZONE;
  const router = useRouter();
  const editing = postId !== null;
  const save = useAction(async (l: string, body: unknown) =>
    editing ? update!(l, postId, body).then((r) => (r.ok ? { ok: true as const, data: { id: postId } } : r)) : create!(l, body),
  );
  const form = useForm<PostFormValues>({ defaultValues: initial });
  const [when, text, date, time, accountId] = useWatch({ control: form.control, name: ["when", "text", "date", "time", "account_id"] });
  const errors = form.formState.errors;
  const msg = (field: keyof PostFormValues) => {
    const m = errors[field]?.message as PostProblem | undefined;
    return m ? t(`errors.${m}`) : undefined;
  };
  const length = [...(text ?? "")].length;
  const today = toWallClock(new Date().toISOString(), zone)?.date;
  const at = when === "at" && date && time ? fromWallClock({ date, time }, zone) : null;

  const facebook = accounts.filter((a) => a.platform === "facebook" && (a.status === "connected" || a.id === initial.account_id));
  const instagram = accounts.filter((a) => a.platform === "instagram" && a.status === "connected");

  const submit = form.handleSubmit(async (values) => {
    form.clearErrors();
    const problems = checkForm(values, new Date(), zone);
    const fields = Object.entries(problems) as [keyof PostFormValues, PostProblem][];
    if (fields.length) {
      for (const [field, problem] of fields) form.setError(field, { message: problem });
      return;
    }
    const body = editing ? updateBody(values, initial, zone) : createBody(values, zone);
    if (editing && Object.keys(body).length === 0) return;
    const result = await save.run([locale, body], editing ? t("saved") : t("created"));
    if (!result.ok) {
      // The API's own checks, put beside their fields.
      for (const [field, code] of Object.entries(result.fields ?? {})) {
        const name = field === "scheduled_for" ? "time" : field;
        if (name in values) form.setError(name as keyof PostFormValues, { message: code === "required" ? "required" : field === "scheduled_for" ? "past" : field === "link" ? "link" : "invalid" });
      }
      return;
    }
    router.push(`/app/posts/${result.data.id}`);
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      {editing && wasApproved && (
        <p className="rounded-xl bg-warning/10 px-4 py-3 text-[13.5px] leading-[1.55] text-warning" role="note">
          {t("backToDraft")}
        </p>
      )}

      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-[13px] font-medium text-ink/80">{t("page")}</legend>
        {facebook.map((a) => (
          <label
            key={a.id}
            className={cn(
              "flex cursor-pointer items-center gap-3 rounded-xl px-4 py-3 ring-1 ring-line transition-colors hover:bg-panel",
              accountId === a.id && "ring-2 ring-ink",
              a.status !== "connected" && "cursor-not-allowed opacity-60",
            )}
          >
            <input type="radio" value={a.id} disabled={a.status !== "connected"} className="accent-ink" {...form.register("account_id")} />
            <PlatformMark platform="facebook" />
            <span className="text-[14px] font-medium">{a.name}</span>
            <span className="ml-auto text-[12.5px] text-muted">{a.status === "connected" ? t("facebookPage") : t("disconnected")}</span>
          </label>
        ))}
        {instagram.map((a) => (
          <div key={a.id} className="flex items-center gap-3 rounded-xl px-4 py-3 opacity-70 ring-1 ring-line" aria-disabled="true">
            <input type="radio" disabled aria-label={a.name} className="accent-ink" />
            <PlatformMark platform="instagram" />
            <span className="text-[14px] font-medium">{a.name}</span>
            <span className="ml-auto text-right text-[12.5px] text-muted">{t("instagramNotYet")}</span>
          </div>
        ))}
        {msg("account_id") && <p className="text-[12.5px] text-bad">{msg("account_id")}</p>}
        <p className="text-[12.5px] text-muted">{t("pageHint")}</p>
      </fieldset>

      <Field label={t("text")} hint={t("textHint")} error={msg("text")}>
        {(ids) => (
          <div className="flex flex-col gap-1">
            <Textarea rows={7} {...ids} {...form.register("text")} />
            <p className={cn("text-right text-[12px] tabular-nums", length > MAX_TEXT ? "text-bad" : "text-faint")} aria-live="polite">
              {t("count", { count: length, max: MAX_TEXT })}
            </p>
          </div>
        )}
      </Field>

      <Field label={t("link")} hint={t("linkHint")} error={msg("link")}>
        {(ids) => <Input type="url" inputMode="url" maxLength={MAX_LINK} placeholder="https://" autoComplete="off" {...ids} {...form.register("link")} />}
      </Field>

      <fieldset className="flex flex-col gap-2">
        <legend className="mb-2 text-[13px] font-medium text-ink/80">{t("when")}</legend>
        <label className="flex cursor-pointer items-center gap-2 text-[14px]">
          <input type="radio" value="approved" className="accent-ink" {...form.register("when")} />
          {t("whenApproved")}
        </label>
        <label className="flex cursor-pointer items-center gap-2 text-[14px]">
          <input type="radio" value="at" className="accent-ink" {...form.register("when")} />
          {t("whenAt")}
        </label>
        {when === "at" && (
          <div className="mt-1 grid gap-4 pl-6 sm:grid-cols-2">
            <Field label={t("date")} error={msg("date")}>
              {(ids) => <Input type="date" min={today} {...ids} {...form.register("date")} />}
            </Field>
            <Field label={t("time")} hint={t("zone")} error={msg("time")}>
              {(ids) => <Input type="time" step={60} {...ids} {...form.register("time")} />}
            </Field>
            {at && <p className="text-[12.5px] text-muted sm:col-span-2">{t("goesOut", { when: format.dateTime(new Date(at), postTimeFormat(zone)) })}</p>}
          </div>
        )}
        <p className="text-[12.5px] text-muted">{t("whenHint")}</p>
      </fieldset>

      <div className="flex justify-end gap-2">
        <Button onClick={() => router.push(editing ? `/app/posts/${postId}` : "/app/posts")}>{t("cancel")}</Button>
        <Button type="submit" variant="primary" size="md" pending={save.pending} disabled={editing && !form.formState.isDirty}>
          {editing ? t("save") : t("create")}
        </Button>
      </div>
    </form>
  );
}
