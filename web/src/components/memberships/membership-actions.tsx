"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Select } from "@/components/app/field";
import { PaymentLink } from "@/components/payments/request-payment";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

import { RenewForm } from "./membership-form";

type Actions = {
  renew: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  cancel: (locale: string, id: string) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  askPayment: (locale: string, id: string, language: unknown) => Promise<ActionResult<{ url: string | null }>>;
};

/**
 * What can be done with a membership: renew it by hand, ask for its
 * payment by a link, cancel it, or delete it if it was recorded by
 * mistake. Each is offered only when the page says it applies.
 */
export function MembershipActions({
  membershipId,
  can,
  actions,
}: {
  membershipId: string;
  can: { renew: boolean; askPayment: boolean; cancel: boolean; remove: boolean };
  actions: Actions;
}) {
  const t = useTranslations("App.memberships");
  const locale = useLocale();
  const router = useRouter();
  const cancel = useAction(actions.cancel);
  const remove = useAction(actions.remove);
  const [renewing, setRenewing] = useState(false);
  const [asking, setAsking] = useState(false);

  return (
    <div className="flex flex-wrap gap-2">
      {can.renew && (
        <Button variant="primary" onClick={() => setRenewing(true)}>
          {t("renew.open")}
        </Button>
      )}
      {can.askPayment && <Button onClick={() => setAsking(true)}>{t("payment.open")}</Button>}
      {can.cancel && (
        <ConfirmButton
          size="md"
          title={t("cancel.title")}
          description={t("cancel.body")}
          confirmLabel={t("cancel.confirm")}
          onConfirm={async () => (await cancel.run([locale, membershipId], t("cancel.done"))).ok}
        >
          {t("cancel.open")}
        </ConfirmButton>
      )}
      {can.remove && (
        <ConfirmButton
          size="md"
          variant="danger-ghost"
          danger
          title={t("delete.title")}
          description={t("delete.body")}
          confirmLabel={t("delete.confirm")}
          onConfirm={async () => {
            const got = await remove.run([locale, membershipId], t("delete.done"));
            if (got.ok) router.push("/app/memberships");
            return got.ok;
          }}
        >
          {t("delete.open")}
        </ConfirmButton>
      )}
      <Dialog open={renewing} onOpenChange={setRenewing} title={t("renew.title")} description={t("renew.hint")} className="max-w-lg">
        <RenewForm membershipId={membershipId} renew={actions.renew} onDone={() => setRenewing(false)} />
      </Dialog>
      <Dialog open={asking} onOpenChange={setAsking} title={t("payment.title")} description={t("payment.hint")} className="max-w-lg">
        <AskPayment membershipId={membershipId} ask={actions.askPayment} />
      </Dialog>
    </div>
  );
}

function AskPayment({ membershipId, ask }: { membershipId: string; ask: Actions["askPayment"] }) {
  const t = useTranslations("App.memberships.payment");
  const locale = useLocale();
  const run = useAction(ask);
  const [language, setLanguage] = useState(locale === "fr" ? "fr" : "en");
  const [link, setLink] = useState<string | null>(null);
  if (link) return <PaymentLink url={link} />;
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={async (e) => {
        e.preventDefault();
        const got = await run.run([locale, membershipId, language], t("made"), { payment_account_required: t("notReady"), conflict: t("cannot") });
        if (got.ok && got.data.url) setLink(got.data.url);
      }}
    >
      <Field label={t("language")} hint={t("languageHint")}>
        {(p) => (
          <Select {...p} value={language} onChange={(e) => setLanguage(e.target.value)}>
            <option value="en">English</option>
            <option value="fr">Français</option>
          </Select>
        )}
      </Field>
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={run.pending}>
          {t("make")}
        </Button>
      </div>
    </form>
  );
}
