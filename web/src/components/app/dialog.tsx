"use client";

import { useTranslations } from "next-intl";
import { AlertDialog, Dialog as RadixDialog } from "radix-ui";
import { useState, type ReactNode } from "react";

import { cn } from "@/lib/cn";

import { Button } from "./button";

// Dialogs on Radix: focus is trapped and returned, Escape closes, and the
// page behind is inert. ConfirmDialog is for what deserves a second
// thought; its action stays open while it runs, and closes when done.

const overlay = "fixed inset-0 z-50 bg-ink/40";
const panel =
  "fixed top-1/2 left-1/2 z-50 w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 rounded-2xl bg-white p-6 shadow-[0_24px_60px_-20px_rgb(15_23_42/0.35)] ring-1 ring-line focus:outline-none";

export function Dialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  className,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: string;
  children: ReactNode;
  className?: string;
}) {
  const t = useTranslations("App.common");
  return (
    <RadixDialog.Root open={open} onOpenChange={onOpenChange}>
      <RadixDialog.Portal>
        <RadixDialog.Overlay className={overlay} />
        <RadixDialog.Content className={cn(panel, className)} {...(description ? {} : { "aria-describedby": undefined })}>
          <RadixDialog.Title className="text-[16px] font-semibold tracking-[-0.01em]">{title}</RadixDialog.Title>
          {description && <RadixDialog.Description className="mt-1.5 text-[13.5px] leading-[1.55] text-muted">{description}</RadixDialog.Description>}
          <div className="mt-5">{children}</div>
          <RadixDialog.Close
            aria-label={t("close")}
            className="absolute top-4 right-4 flex size-8 items-center justify-center rounded-lg text-faint hover:bg-ink/[0.04] hover:text-ink"
          >
            <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" aria-hidden="true">
              <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
            </svg>
          </RadixDialog.Close>
        </RadixDialog.Content>
      </RadixDialog.Portal>
    </RadixDialog.Root>
  );
}

/**
 * A button that asks before it acts. `onConfirm` returns whether it worked:
 * the dialog closes then, and stays open (to try again) otherwise.
 */
export function ConfirmButton({
  children,
  title,
  description,
  confirmLabel,
  onConfirm,
  danger = false,
  variant = "secondary",
  size = "sm",
  disabled,
}: {
  children: ReactNode;
  title: string;
  description: string;
  confirmLabel: string;
  onConfirm: () => Promise<boolean>;
  danger?: boolean;
  variant?: "primary" | "secondary" | "ghost" | "danger-ghost" | "danger";
  size?: "sm" | "md";
  disabled?: boolean;
}) {
  const t = useTranslations("App.common");
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  const confirm = async () => {
    setPending(true);
    try {
      if (await onConfirm()) setOpen(false);
    } finally {
      setPending(false);
    }
  };
  return (
    <AlertDialog.Root open={open} onOpenChange={(o) => !pending && setOpen(o)}>
      <AlertDialog.Trigger asChild>
        <Button variant={variant} size={size} disabled={disabled}>
          {children}
        </Button>
      </AlertDialog.Trigger>
      <AlertDialog.Portal>
        <AlertDialog.Overlay className={overlay} />
        <AlertDialog.Content className={panel}>
          <AlertDialog.Title className="text-[16px] font-semibold tracking-[-0.01em]">{title}</AlertDialog.Title>
          <AlertDialog.Description className="mt-1.5 text-[13.5px] leading-[1.55] text-muted">{description}</AlertDialog.Description>
          <div className="mt-6 flex justify-end gap-2">
            <AlertDialog.Cancel asChild>
              <Button disabled={pending}>{t("cancel")}</Button>
            </AlertDialog.Cancel>
            {/* Not AlertDialog.Action, which would close before the work is done. */}
            <Button variant={danger ? "danger" : "primary"} pending={pending} onClick={confirm}>
              {confirmLabel}
            </Button>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  );
}
