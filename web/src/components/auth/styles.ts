// Button styles shared by the log-in, sign-up and sign-in problem pages.
// Kept out of the client components so server components can use them.

/** The main action. */
export const primaryButton =
  "press flex h-11 w-full items-center justify-center rounded-full bg-ink text-[15px] font-medium text-white transition-colors hover:bg-ink-soft/85 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink";

/** A quieter action beside it. */
export const secondaryButton =
  "press flex h-11 w-full items-center justify-center rounded-full border border-line bg-white text-[15px] font-medium transition-colors hover:bg-panel focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink";
