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

/**
 * Suspends a workspace or lifts its suspension (decision 0077): a reason
 * for Writ's own record, then who the platform admin is (passkey, or
 * password and second step), as for changing one's own sign-in methods.
 */
export function WorkspaceSuspension({ id, name, suspended, change }: { id: string; name: string; suspended: boolean; change: Change }) {
  const t = useTranslations("App.admin.workspaces");
  const tm = useTranslations("App.signInMethods");
  const te = useTranslations("Auth.signIn.errors");
  const locale = useLocale();
  const [view, dispatch, pending] = useActionState(change, { step: "idle" } satisfies MethodsView as MethodsView);
  const [asking, setAsking] = useState(false);
  const [closed, setClosed] = useState<MethodsView | null>(null);

  const send = (fields: Record<string, string>) => {
    const form = new FormData();
    for (const [k, v] of Object.entries({ ...fields, workspace: id, locale })) form.set(k, v);
    startTransition(() => dispatch(form));
  };

  useEffect(() => {
    if (view.done === "suspended") toast.success(t("doneSuspended", { name }));
    if (view.done === "unsuspended") toast.success(t("doneUnsuspended", { name }));
  }, [view, t, name]);

  const words = (error: NonNullable<MethodsView["error"]>) => {
    if (error === "invalid") return t("reasonInvalid");
    if (error === "not_set_up") return t("notSetUp");
    if (error === "confirm_failed" || error === "expired") return tm(`errors.${error}`);
    if (error === "last" || error === "last_owner" || error === "account_closed" || error === "conflict") return tm("errors.invalid");
    return te(error);
  };

  const action = suspended ? "unsuspend" : "suspend";
  const submitReason = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const value = new FormData(e.currentTarget).get("reason");
    setAsking(false);
    send({ intent: "want", action, reason: typeof value === "string" ? value : "" });
  };

  return (
    <div className="flex flex-col items-start gap-4" data-suspension>
      <p className="max-w-2xl text-[13.5px] leading-[1.55] text-ink/80">{suspended ? t("suspendedIntro") : t("suspendIntro")}</p>
      {view.step === "idle" && view.error && (
        <p role="alert" data-suspension-error className="rounded-lg bg-panel px-3 py-2.5 text-[13.5px]">
          {words(view.error)}
        </p>
      )}
      <Button size="sm" variant={suspended ? "secondary" : "danger"} disabled={pending} onClick={() => setAsking(true)}>
        {suspended ? t("unsuspend") : t("suspend")}
      </Button>
      <Dialog
        open={asking}
        onOpenChange={setAsking}
        title={suspended ? t("unsuspendDialog", { name }) : t("suspendDialog", { name })}
        description={suspended ? t("suspendedIntro") : t("suspendIntro")}
      >
        <form onSubmit={submitReason} className="flex flex-col items-start gap-4">
          <Field label={t("reason")} hint={t("reasonHint")}>
            {(ids) => <Textarea {...ids} name="reason" required maxLength={500} rows={3} />}
          </Field>
          <p className="text-[12.5px] text-muted">{t("confirmNote")}</p>
          <Button type="submit" variant={suspended ? "primary" : "danger"} pending={pending}>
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
