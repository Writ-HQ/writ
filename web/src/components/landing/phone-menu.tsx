"use client";

import { useEffect, useRef, type ReactNode } from "react";

// The navbar's menu on small screens: a disclosure that works without
// JavaScript, and with it also closes when a link in it is followed, on
// Escape, and on a tap outside. Its panel scrolls by itself when it is
// taller than the screen.
export function PhoneMenu({ label, children }: { label: string; children: ReactNode }) {
  const menu = useRef<HTMLDetailsElement>(null);

  useEffect(() => {
    const onPointerDown = (e: PointerEvent) => {
      if (menu.current?.open && !menu.current.contains(e.target as Node)) menu.current.open = false;
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || !menu.current?.open) return;
      menu.current.open = false;
      menu.current.querySelector("summary")?.focus();
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, []);

  return (
    <details ref={menu} className="group relative lg:hidden">
      <summary className="press flex h-8 w-8 cursor-pointer list-none items-center justify-center rounded-full ring-1 ring-line in-data-nav-dark:ring-white/30 [&::-webkit-details-marker]:hidden">
        <span className="sr-only">{label}</span>
        <span aria-hidden="true" className="flex flex-col gap-1">
          <span className="block h-px w-3.5 bg-ink transition in-data-nav-dark:bg-white group-open:translate-y-[2.5px] group-open:rotate-45" />
          <span className="block h-px w-3.5 bg-ink transition in-data-nav-dark:bg-white group-open:-translate-y-[2.5px] group-open:-rotate-45" />
        </span>
      </summary>
      <div
        onClick={(e) => {
          if (menu.current && (e.target as Element).closest("a")) menu.current.open = false;
        }}
        className="absolute top-11 right-0 max-h-[calc(100dvh-10rem)] w-[min(88vw,360px)] overflow-y-auto overscroll-contain rounded-xl bg-white p-3 shadow-[0_12px_40px_-12px_rgb(0_0_0/0.25)] ring-1 ring-line"
      >
        {children}
      </div>
    </details>
  );
}
