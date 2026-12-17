"use client";

import { useEffect, useRef, useState, type KeyboardEvent } from "react";

import { LOGOUT_ROUTE } from "../../lib/auth/paths";

/** How long the button must be held before it signs out, in milliseconds. */
export const HOLD_MS = 1200;

/**
 * One button that signs out only once held down for HOLD_MS, with the
 * mouse, a finger, or Space or Enter. A black fill grows across it while
 * held; letting go early empties it and nothing happens. It posts the
 * same form as SignOutForm, so another site still cannot sign anyone out.
 */
export function HoldToSignOut({ locale, label }: { locale: string; label: string }) {
  const form = useRef<HTMLFormElement>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [holding, setHolding] = useState(false);

  const stop = () => {
    if (timer.current) clearTimeout(timer.current);
    timer.current = null;
    setHolding(false);
  };
  const start = () => {
    if (timer.current) return;
    setHolding(true);
    timer.current = setTimeout(() => {
      timer.current = null;
      form.current?.requestSubmit();
    }, HOLD_MS);
  };
  useEffect(() => stop, []);

  const isHoldKey = (e: KeyboardEvent) => e.key === " " || e.key === "Enter";

  return (
    <form ref={form} method="post" action={LOGOUT_ROUTE} className="w-full">
      <input type="hidden" name="locale" value={locale} />
      <button
        type="button"
        data-hold-to-sign-out
        onPointerDown={(e) => {
          if (e.button === 0) start();
        }}
        onPointerUp={stop}
        onPointerLeave={stop}
        onPointerCancel={stop}
        onContextMenu={(e) => e.preventDefault()}
        onKeyDown={(e) => {
          if (!isHoldKey(e)) return;
          e.preventDefault();
          if (!e.repeat) start();
        }}
        onKeyUp={(e) => {
          if (isHoldKey(e)) stop();
        }}
        onBlur={stop}
        className="relative h-11 w-full touch-none overflow-hidden rounded-lg bg-white text-[15px] font-medium text-ink ring-1 ring-line select-none"
      >
        <span
          aria-hidden="true"
          className="absolute inset-y-0 left-0 bg-ink"
          style={{
            width: holding ? "100%" : "0%",
            transition: holding ? `width ${HOLD_MS}ms linear` : "width 200ms ease-out",
          }}
        />
        {/* The label twice: dark over the white, white over the fill. */}
        <span className="relative">{label}</span>
        <span
          aria-hidden="true"
          className="absolute inset-0 flex items-center justify-center text-white"
          style={{
            clipPath: holding ? "inset(0 0 0 0)" : "inset(0 100% 0 0)",
            transition: holding ? `clip-path ${HOLD_MS}ms linear` : "clip-path 200ms ease-out",
          }}
        >
          {label}
        </span>
      </button>
    </form>
  );
}
