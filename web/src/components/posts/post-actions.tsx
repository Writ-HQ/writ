"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { MAX_NOTE } from "@/lib/posts/posts";

type Act = (locale: string, id: string) => Promise<ActionResult>;

/** Asks for approval: a draft waits for an owner or admin. */
export function SubmitPost({ postId, submit }: { postId: string; submit: Act }) {
  const t = useTranslations("App.post");
  const locale = useLocale();
  const run = useAction(submit);
  return (
    <Button variant="primary" pending={run.pending} onClick={() => void run.run([locale, postId], t("submitted"))}>
      {t("submit")}
    </Button>
  );
}

/** Approves and schedules a post, saying where and when it will go. */
export function ApprovePost({ postId, page, when, approve }: { postId: string; page: string; when: string | null; approve: Act }) {
  const t = useTranslations("App.post");
  const locale = useLocale();
  const run = useAction(approve);
  return (
    <ConfirmButton
      size="md"
      variant="primary"
      title={t("approveTitle")}
      description={when ? t("approveBodyAt", { page, when }) : t("approveBodyNow", { page })}
      confirmLabel={when ? t("approveSchedule") : t("approvePublish")}
      onConfirm={async () => (await run.run([locale, postId], when ? t("approvedAt", { when }) : t("approvedNow"))).ok}
    >
      {t("approve")}
    </ConfirmButton>
  );
}

/** Sends a post waiting for approval back to its author, saying why. */
export function RejectPost({ postId, reject }: { postId: string; reject: (locale: string, id: string, note: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.post");
  const locale = useLocale();
  const run = useAction(reject);
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState("");
  const [missing, setMissing] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>{t("reject")}</Button>
      <Dialog open={open} onOpenChange={(o) => !run.pending && setOpen(o)} title={t("rejectTitle")} description={t("rejectBody")}>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (!note.trim()) return setMissing(true);
            void run.run([locale, postId, note], t("rejected")).then((r) => {
              if (!r.ok) return;
              setNote("");
              setOpen(false);
            });
          }}
        >
          <Field label={t("note")} hint={t("noteHint")} error={missing && !note.trim() ? t("noteRequired") : undefined}>
            {(ids) => <Textarea rows={4} maxLength={MAX_NOTE} value={note} onChange={(e) => setNote(e.target.value)} {...ids} />}
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setOpen(false)} disabled={run.pending}>
              {t("cancel")}
            </Button>
            <Button type="submit" variant="primary" pending={run.pending}>
              {t("rejectConfirm")}
            </Button>
          </div>
        </form>
      </Dialog>
    </>
  );
}

/** Deletes a post from Writ. A published one stays on Facebook. */
export function DeletePost({ postId, published, remove }: { postId: string; published: boolean; remove: Act }) {
  const t = useTranslations("App.post");
  const locale = useLocale();
  const router = useRouter();
  const run = useAction(remove);
  return (
    <ConfirmButton
      size="md"
      variant="danger-ghost"
      title={t("deleteTitle")}
      description={published ? t("deleteBodyPublished") : t("deleteBody")}
      confirmLabel={t("delete")}
      danger
      onConfirm={async () => {
        const result = await run.run([locale, postId], t("deleted"));
        if (!result.ok) return false;
        router.push("/app/posts");
        return true;
      }}
    >
      {t("delete")}
    </ConfirmButton>
  );
}
