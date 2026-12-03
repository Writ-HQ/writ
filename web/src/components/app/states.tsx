import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

// What a page shows instead of data: nothing yet, not allowed, or it could
// not be loaded. All are calm panels in the page's own frame.

function Panel({ title, body, action, tone = "plain", className }: { title: string; body?: string; action?: ReactNode; tone?: "plain" | "bad"; className?: string }) {
  return (
    <div className={cn("flex flex-col items-center rounded-[20px] bg-white px-6 py-14 text-center ring-1 ring-line", className)} role={tone === "bad" ? "alert" : undefined}>
      <p className={cn("text-[15px] font-semibold tracking-[-0.01em]", tone === "bad" && "text-bad")}>{title}</p>
      {body && <p className="mt-1.5 max-w-sm text-[13.5px] leading-[1.55] text-muted">{body}</p>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

export function EmptyState(props: { title: string; body?: string; action?: ReactNode; className?: string }) {
  return <Panel {...props} />;
}

export function NoAccess(props: { title: string; body: string }) {
  return <Panel {...props} />;
}

export function LoadError(props: { title: string; body: string; action?: ReactNode }) {
  return <Panel {...props} tone="bad" />;
}

/** A grey placeholder bar while a page loads. */
export function Skeleton({ className }: { className?: string }) {
  return <div className={cn("animate-pulse rounded-lg bg-ink/[0.05]", className)} />;
}
