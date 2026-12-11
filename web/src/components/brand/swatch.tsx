"use client";

import { useEffect, useState } from "react";

type Props = { hex: string; text: string; ratio: string; copy: string; copied: string };

/** A colour that copies its HEX code when clicked. */
export function Swatch({ hex, text, ratio, copy, copied }: Props) {
  const [done, setDone] = useState(false);

  useEffect(() => {
    if (!done) return;
    const timer = setTimeout(() => setDone(false), 1500);
    return () => clearTimeout(timer);
  }, [done]);

  return (
    <button
      type="button"
      aria-label={copy}
      onClick={() => {
        navigator.clipboard.writeText(hex).then(
          () => setDone(true),
          () => {},
        );
      }}
      style={{ backgroundColor: hex, color: text }}
      className="flex h-28 w-full cursor-pointer items-end rounded-[14px] p-3.5 text-left text-xs ring-1 ring-ink/[0.06] ring-inset focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
    >
      <span aria-live="polite">{done ? copied : `Aa · ${ratio}`}</span>
    </button>
  );
}
