"use client";

import { useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button, type ButtonProps } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import { NAME_MAX } from "@/lib/email/email";

/**
 * A button that asks for a name before it acts: saving a mailing as a
 * template, or starting a mailing from one. `onSubmit` returns whether it
 * worked: the dialog closes then, and stays open (to try again) otherwise.
 */
export function NameButton({
  children,
  title,
  description,
  label,
  submitLabel,
  defaultName,
  pending,
  onSubmit,
  ...button
}: Omit<ButtonProps, "onSubmit" | "title"> & {
  title: string;
  description?: string;
  label: string;
  submitLabel: string;
  defaultName: string;
  pending: boolean;
  onSubmit: (name: string) => Promise<boolean>;
}) {
  const t = useTranslations("App.email.form");
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(defaultName);
  const [error, setError] = useState<string | undefined>();
  const formId = useId();
  const submit = async () => {
    const trimmed = name.trim();
    if (!trimmed) return setError(t("errors.nameRequired"));
    if (trimmed.length > NAME_MAX) return setError(t("errors.tooLong"));
    setError(undefined);
    if (await onSubmit(trimmed)) setOpen(false);
  };
  return (
    <>
      <Button
        {...button}
        onClick={() => {
          setName(defaultName);
          setError(undefined);
          setOpen(true);
        }}
      >
        {children}
      </Button>
      <Dialog open={open} onOpenChange={setOpen} title={title} description={description}>
        <form
          id={formId}
          noValidate
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          <Field label={label} error={error}>
            {(ids) => <Input maxLength={NAME_MAX} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} {...ids} />}
          </Field>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setOpen(false)}>{t("cancel")}</Button>
            <Button type="submit" variant="primary" pending={pending}>
              {submitLabel}
            </Button>
          </div>
        </form>
      </Dialog>
    </>
  );
}
