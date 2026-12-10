"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { REVIEW_NOTE_MAX } from "@/lib/reviews/reviews";

import { Button } from "./button";
import { ConfirmButton, Dialog } from "./dialog";
import { Field, Textarea } from "./field";

/**
 * Approve or refuse one mailing waiting for review (decision 0067).
 * Approving sends it at once; refusing returns it to the workspace as a
 * draft, with the note if there is one. Either way the sender is emailed.
 */
export function ReviewDecision({
  tenantId,
  mailingId,
  name,
  approve,
  refuse,
}: {
  tenantId: string;
  mailingId: string;
  /** The workspace's name, for the confirmations. */
  name: string;
  approve: (locale: string, tenantId: string, mailingId: string) => Promise<ActionResult>;
  refuse: (locale: string, tenantId: string, mailingId: string, note: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.reviews");
  const locale = useLocale();
  const yes = useAction(approve);
  const no = useAction(refuse);
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState("");
  const tooLong = note.trim().length > REVIEW_NOTE_MAX;
  // Another reviewer decided first, or its sender took it back.
  const gone = { not_found: t("gone") };

  return (
    <div className="flex flex-wrap gap-2">
      <ConfirmButton
        variant="primary"
        title={t("approveTitle", { name })}
        description={t("approveBody")}
        confirmLabel={t("approve")}
        onConfirm={async () => (await yes.run([locale, tenantId, mailingId], t("approved"), gone)).ok}
      >
        {t("approve")}
      </ConfirmButton>
      <Button size="sm" onClick={() => setOpen(true)}>
        {t("refuse")}
      </Button>
      <Dialog open={open} onOpenChange={(o) => !no.pending && setOpen(o)} title={t("refuseTitle", { name })} description={t("refuseBody")}>
        <form
          className="flex flex-col gap-4"
          onSubmit={async (e) => {
            e.preventDefault();
            if (tooLong) return;
            const result = await no.run([locale, tenantId, mailingId, note], t("refused"), gone);
            if (result.ok) {
              setOpen(false);
              setNote("");
            }
          }}
        >
          <Field
            label={t("note")}
            hint={t("noteHint", { max: REVIEW_NOTE_MAX })}
            error={tooLong ? t("noteTooLong", { max: REVIEW_NOTE_MAX }) : undefined}
          >
            {(props) => <Textarea {...props} value={note} onChange={(e) => setNote(e.target.value)} rows={4} />}
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" disabled={no.pending} onClick={() => setOpen(false)}>
              {t("cancel")}
            </Button>
            <Button type="submit" variant="danger" pending={no.pending} disabled={tooLong}>
              {t("refuse")}
            </Button>
          </div>
        </form>
      </Dialog>
    </div>
  );
}
