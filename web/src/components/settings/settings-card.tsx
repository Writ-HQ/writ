import type { ReactNode } from "react";

/** A section of the Settings page: a card with its heading, a line about it, and its controls. */
export function SettingsCard({
  headingId,
  title,
  body,
  action,
  children,
}: {
  headingId: string;
  title: string;
  body?: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 max-w-2xl">
          <h2 id={headingId} className="text-[15px] font-semibold tracking-[-0.01em]">
            {title}
          </h2>
          {body && <p className="mt-0.5 text-[13.5px] text-muted">{body}</p>}
        </div>
        {action}
      </div>
      <div className="mt-4">{children}</div>
    </div>
  );
}
