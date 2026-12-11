"use client";

import { useTranslations } from "next-intl";
import { useEffect, useRef, useState, type InputHTMLAttributes } from "react";

import { Eye, EyeOff } from "../ui/icons";
import { cn } from "../../lib/cn";

/**
 * A password with a button that shows what was typed. Hidden again when the
 * form is sent, so that it is not left on the screen and the browser does
 * not remember it as ordinary text.
 */
export function PasswordInput({ className, ...rest }: Omit<InputHTMLAttributes<HTMLInputElement>, "type">) {
  const t = useTranslations("Auth.passwordField");
  const [shown, setShown] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const form = input.current?.form;
    const hide = () => setShown(false);
    form?.addEventListener("submit", hide);
    return () => form?.removeEventListener("submit", hide);
  }, []);

  const label = shown ? t("hide") : t("show");
  const Icon = shown ? EyeOff : Eye;
  return (
    <span className="relative block w-full">
      {/* Edge draws an eye of its own: that one is hidden. */}
      <input
        {...rest}
        ref={input}
        type={shown ? "text" : "password"}
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        className={cn(className, "pr-11 [&::-ms-reveal]:hidden")}
      />
      <button
        type="button"
        onClick={() => setShown(!shown)}
        aria-label={label}
        title={label}
        className="absolute inset-y-0 right-0 flex w-11 items-center justify-center rounded-[10px] text-muted transition-colors hover:text-ink focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ink"
      >
        <Icon className="size-[18px]" />
      </button>
    </span>
  );
}
