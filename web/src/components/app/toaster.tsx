"use client";

import { Toaster as Sonner } from "sonner";

// Short notes after an action: what was done, or why it was not. Mounted
// once in the app layout.
export function Toaster() {
  return (
    <Sonner
      position="bottom-right"
      toastOptions={{
        classNames: {
          toast: "!rounded-xl !bg-white !text-ink !ring-1 !ring-line !border-0 !shadow-[0_12px_32px_-12px_rgb(15_23_42/0.25)] !text-[13.5px]",
          description: "!text-muted",
          error: "!text-bad",
        },
      }}
    />
  );
}
