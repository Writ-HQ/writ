"use client";

import { useTranslations } from "next-intl";
import type { UseFormRegister, FieldErrors, Path } from "react-hook-form";
import { z } from "zod";

import { Field, Input, Select } from "@/components/app/field";
import { provinces, type AddressFormValues } from "@/lib/people/people";

/** Postal codes in Canada: A1A 1A1, with or without the space. */
const CA_POSTAL = /^[A-Za-z]\d[A-Za-z] ?\d[A-Za-z]\d$/;

/** An address as typed, checked the way the API will check it. */
export const addressSchema = z
  .object({
    line1: z.string().trim().min(1, "required").max(200),
    line2: z.string().trim().max(200),
    city: z.string().trim().min(1, "required").max(100),
    region: z.string().trim().max(100),
    postal_code: z.string().trim().max(20),
    country: z.string().trim().regex(/^[A-Za-z]{2}$/, "invalid"),
  })
  .superRefine((a, ctx) => {
    if (a.country.toUpperCase() !== "CA") return;
    if (!(provinces as readonly string[]).includes(a.region.toUpperCase())) ctx.addIssue({ code: "custom", path: ["region"], message: "required" });
    if (a.postal_code && !CA_POSTAL.test(a.postal_code)) ctx.addIssue({ code: "custom", path: ["postal_code"], message: "invalid" });
  });

/** The address inputs, for a form whose values hold an address at `prefix`. */
export function AddressFields<T extends Record<string, unknown>>({
  register,
  errors,
  prefix,
  country,
}: {
  register: UseFormRegister<T>;
  errors: FieldErrors<AddressFormValues> | undefined;
  /** Where the address sits in the form's values, such as "address"; "" when it is the whole form. */
  prefix: string;
  /** The country chosen, which decides how region and postal code are asked for. */
  country: string;
}) {
  const t = useTranslations("App.address");
  const at = (k: keyof AddressFormValues) => (prefix ? `${prefix}.${k}` : k) as Path<T>;
  const err = (k: keyof AddressFormValues) => {
    const m = errors?.[k]?.message;
    return m ? (m === "required" ? t("required") : t(`invalid.${k}`)) : undefined;
  };
  const canada = country.trim().toUpperCase() === "CA" || !country.trim();
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <Field label={t("line1")} error={err("line1")} className="sm:col-span-2">
        {(ids) => <Input autoComplete="off" {...ids} {...register(at("line1"))} />}
      </Field>
      <Field label={t("line2")} hint={t("line2Hint")} error={err("line2")} className="sm:col-span-2">
        {(ids) => <Input autoComplete="off" {...ids} {...register(at("line2"))} />}
      </Field>
      <Field label={t("city")} error={err("city")}>
        {(ids) => <Input autoComplete="off" {...ids} {...register(at("city"))} />}
      </Field>
      <Field label={canada ? t("province") : t("region")} error={err("region")}>
        {(ids) =>
          canada ? (
            <Select {...ids} {...register(at("region"))}>
              <option value="">{t("choose")}</option>
              {provinces.map((p) => (
                <option key={p} value={p}>
                  {t(`provinces.${p}`)}
                </option>
              ))}
            </Select>
          ) : (
            <Input autoComplete="off" {...ids} {...register(at("region"))} />
          )
        }
      </Field>
      <Field label={canada ? t("postalCode") : t("postcode")} error={err("postal_code")}>
        {(ids) => <Input autoComplete="off" {...ids} {...register(at("postal_code"))} />}
      </Field>
      <Field label={t("country")} hint={t("countryHint")} error={err("country")}>
        {(ids) => <Input autoComplete="off" maxLength={2} className="uppercase" {...ids} {...register(at("country"))} />}
      </Field>
    </div>
  );
}
