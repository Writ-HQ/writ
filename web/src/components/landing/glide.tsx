"use client";

import { useRef, useState, type FocusEvent, type ReactNode } from "react";

// A list whose hover background is one shared highlight that glides to the
// item under the pointer (or with keyboard focus), instead of each item
// lighting up on its own. Items mark themselves with data-glide. When the
// pointer leaves, the highlight fades where it is; when it comes back it
// appears on the new item at once rather than sliding from the old one.
// Still for people who ask for less motion.
export function Glide({ children, className = "" }: { children: ReactNode; className?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [box, setBox] = useState({ top: 0, height: 0, visible: false, jump: true });

  const show = (target: EventTarget) => {
    const item = (target as HTMLElement).closest<HTMLElement>("[data-glide]");
    if (!item || !ref.current?.contains(item)) return;
    setBox((b) => ({ top: item.offsetTop, height: item.offsetHeight, visible: true, jump: !b.visible }));
  };
  const hide = () => setBox((b) => ({ ...b, visible: false }));
  const blur = (e: FocusEvent<HTMLDivElement>) => {
    if (!ref.current?.contains(e.relatedTarget as Node | null)) hide();
  };

  return (
    <div ref={ref} className={`relative ${className}`} onPointerOver={(e) => show(e.target)} onFocus={(e) => show(e.target)} onPointerLeave={hide} onBlur={blur}>
      <span
        aria-hidden="true"
        className={`pointer-events-none absolute inset-x-0 top-0 rounded-[8px] bg-[#f3f3f3] ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none ${
          box.jump ? "transition-opacity duration-150" : "transition-[translate,height,opacity] duration-300"
        }`}
        style={{ translate: `0 ${box.top}px`, height: box.height, opacity: box.visible ? 1 : 0 }}
      />
      {children}
    </div>
  );
}
