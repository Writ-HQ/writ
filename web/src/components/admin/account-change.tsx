"use client";

import { useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useState, type FormEvent } from "react";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Textarea } from "@/components/app/field";
import { ConfirmStep } from "@/components/settings/sign-in-methods";
import type { MethodsView } from "@/lib/auth/methods-flow";

type Change = (prev: MethodsView, form: FormData) => Promise<MethodsView>;

/** The most each reason may hold, as the API takes it. */
const MAX_REASON = { lock: 200, unlock: 200, close: 500 } as const;

/**
 * Locks, unlocks or closes an account (decision 0078): a reason for
 * Writ's own record, then who the platform admin is (passkey, or password
 * and second step), as for suspending a workspace.
 */
export function AccountChange({ id, name, action, change }: { id: string; name: string; action: "lock" | "unlock" | "close"; change: Change }) {
  const t = useTranslations("App.admin.accounts");
  const tm = useTranslations("App.signInMethods");
  const te = useTranslations("Auth.signIn.errors");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(change, { step: "idle" } satisfies MethodsView as MethodsView);
  const [asking, setAsking] = useState(false);
  const [closed, setClosed] = useState<MethodsView | null>(null);

  const send = (fields: Record<string, string>) => {
    const form = new FormData();
    for (const [k, v] of Object.entries({ ...fields, account: id, locale })) form.set(k, v);
    startTransition(() => dispatch(form));
  };

  useEffect(() => {
    if (view.done === "locked") toast.success(t("doneLocked", { name }));
    if (view.done === "unlocked") toast.success(t("doneUnlocked", { name }));
    if (view.done === "closed") toast.success(t("doneClosed"));
  }, [view, t, name]);

  const words = (error: NonNullable<MethodsView["error"]>) => {
    switch (error) {
      case "invalid":
        return action === "close" ? t("reasonInvalidClose") : t("reasonInvalidLock");
      case "not_set_up":
        return t("notSetUp");
      case "last_owner":
        return t("lastOwner");
      case "account_closed":
        return t("alreadyClosed");
      case "conflict":
        return t("conflict");
      case "unavailable":
        return action === "close" ? t("unavailable") : te(error);
      case "confirm_failed":
      case "expired":
        return tm(`errors.${error}`);
      case "last":
        return tm("errors.invalid");
      default:
        return te(error);
    }
  };

  const submitReason = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const value = new FormData(e.currentTarget).get("reason");
    setAsking(false);
    send({ intent: "want", action, reason: typeof value === "string" ? value : "" });
  };

  const label = { lock: t("lock"), unlock: t("unlock"), close: t("close") }[action];
  const title = { lock: t("lockDialog", { name }), unlock: t("unlockDialog", { name }), close: t("closeDialog", { name }) }[action];
  const intro = { lock: t("lockIntro"), unlock: t("lockedIntro"), close: t("closeIntro") }[action];

  return (
    <div className="flex flex-col items-start gap-3" data-account-change={action}>
      {view.step === "idle" && view.error && (
        <p role="alert" data-account-error className="rounded-lg bg-panel px-3 py-2.5 text-[13.5px]">
          {words(view.error)}
        </p>
      )}
      <Button size="sm" variant={action === "unlock" ? "secondary" : "danger"} disabled={pending} onClick={() => setAsking(true)}>
        {label}
      </Button>
      <Dialog open={asking} onOpenChange={setAsking} title={title} description={intro}>
        <form onSubmit={submitReason} className="flex flex-col items-start gap-4">
          <Field label={t("reason")} hint={t("reasonHint")}>
            {(ids) => <Textarea {...ids} name="reason" required maxLength={MAX_REASON[action]} rows={3} />}
          </Field>
          <p className="text-[12.5px] text-muted">{t("confirmNote")}</p>
          <Button type="submit" variant={action === "unlock" ? "primary" : "danger"} pending={pending}>
            {t("continue")}
          </Button>
        </form>
      </Dialog>
      <Dialog open={view.step !== "idle" && closed !== view} onOpenChange={(open) => !open && setClosed(view)} title={tm("confirm.title")} description={tm("confirm.body")}>
        <ConfirmStep key={view.step} view={view} pending={pending} send={send} error={view.error ? words(view.error) : undefined} />
      </Dialog>
    </div>
  );
}
