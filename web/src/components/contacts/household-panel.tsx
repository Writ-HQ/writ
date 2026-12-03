"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { addressLines, addressToInput, emptyAddress, fullName, toAddressInput, type AddressFormValues } from "@/lib/people/people";
import type { components } from "@/lib/api/schema.gen";

import { AddressFields, addressSchema } from "./address-fields";

type Household = components["schemas"]["HouseholdDetail"];
type Move = (locale: string, id: string, address: unknown) => Promise<ActionResult>;

/**
 * Where the person lives and who else lives there. Moving the person gives
 * them the household at the new address; changing the household's address
 * moves everyone in it.
 */
export function HouseholdPanel({
  personId,
  household,
  canWrite,
  movePerson,
  moveHousehold,
}: {
  personId: string;
  household: Household | null;
  canWrite: boolean;
  movePerson: Move;
  moveHousehold: Move;
}) {
  const t = useTranslations("App.person");
  const [editing, setEditing] = useState<"person" | "household" | null>(null);
  const others = household?.members.filter((m) => m.id !== personId) ?? [];
  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      {household ? (
        <address className="not-italic">
          {addressLines(household.address).map((line) => (
            <span key={line} className="block">
              {line}
            </span>
          ))}
        </address>
      ) : (
        <p className="text-muted">{t("noAddress")}</p>
      )}
      {others.length > 0 && (
        <div>
          <p className="text-[12px] text-muted">{t("livesWith")}</p>
          <ul className="mt-1 flex flex-wrap gap-x-3 gap-y-1">
            {others.map((m) => (
              <li key={m.id}>
                <Link href={`/app/contacts/${m.id}`} className="underline-offset-2 hover:underline">
                  {fullName(m) ?? t("unnamed")}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      )}
      {canWrite && (
        <div className="mt-1 flex flex-wrap gap-2">
          <Button size="sm" onClick={() => setEditing("person")}>
            {household ? t("move") : t("addAddress")}
          </Button>
          {household && others.length > 0 && (
            <Button size="sm" variant="ghost" onClick={() => setEditing("household")}>
              {t("moveEveryone")}
            </Button>
          )}
        </div>
      )}
      <Dialog
        open={editing !== null}
        onOpenChange={(o) => !o && setEditing(null)}
        title={editing === "household" ? t("moveEveryoneTitle") : household ? t("moveTitle") : t("addAddressTitle")}
        description={editing === "household" ? t("moveEveryoneBody", { count: (household?.members.length ?? 0) }) : t("moveBody")}
        className="max-w-lg"
      >
        {editing && (
          <AddressForm
            initial={editing === "household" && household ? addressToInput(household.address) : emptyAddress}
            save={(locale, address) =>
              editing === "household" && household ? moveHousehold(locale, household.id, address) : movePerson(locale, personId, address)
            }
            onDone={() => setEditing(null)}
          />
        )}
      </Dialog>
    </div>
  );
}

function AddressForm({
  initial,
  save,
  onDone,
}: {
  initial: AddressFormValues;
  save: (locale: string, address: unknown) => Promise<ActionResult>;
  onDone: () => void;
}) {
  const t = useTranslations("App.person");
  const locale = useLocale();
  const { run, pending } = useAction(save);
  const form = useForm<AddressFormValues>({ resolver: zodResolver(addressSchema), defaultValues: initial });
  const country = useWatch({ control: form.control, name: "country" });
  const submit = form.handleSubmit(async (values) => {
    const result = await run([locale, toAddressInput(values)], t("moved"));
    if (result.ok) onDone();
  });
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <AddressFields register={form.register} errors={form.formState.errors} prefix="" country={country} />
      <div className="flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("saveAddress")}
        </Button>
      </div>
    </form>
  );
}
