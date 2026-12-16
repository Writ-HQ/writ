import type { ReactNode, SVGProps } from "react";

// The contact page's card icons: two-tone line drawings on a 24px grid, a
// soft fill under a 1.6px outline, both in the current colour. Drawn for
// the raised tile they sit on (ContactIconTile).

type Props = SVGProps<SVGSVGElement>;

function Base({ children, ...props }: Props) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...props}>
      {children}
    </svg>
  );
}

const SOFT = { fill: "currentColor", fillOpacity: 0.16, stroke: "none" } as const;

/** A demo: a screen playing a walkthrough. */
export function DemoIcon(props: Props) {
  return (
    <Base {...props}>
      <rect x="3" y="4.5" width="18" height="12.5" rx="2.5" {...SOFT} />
      <rect x="3" y="4.5" width="18" height="12.5" rx="2.5" />
      <path d="M10.5 8.6v4.3l3.6-2.15-3.6-2.15z" fill="currentColor" />
      <path d="M8.5 20.5h7M12 17v3.5" />
    </Base>
  );
}

/** Help: a lifebuoy. */
export function SupportIcon(props: Props) {
  return (
    <Base {...props}>
      <path d="M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zm0 5.2a3.8 3.8 0 1 1 0 7.6 3.8 3.8 0 0 1 0-7.6z" {...SOFT} fillRule="evenodd" />
      <circle cx="12" cy="12" r="9" />
      <circle cx="12" cy="12" r="3.8" />
      <path d="M5.6 5.6l3.7 3.7M14.7 14.7l3.7 3.7M18.4 5.6l-3.7 3.7M9.3 14.7l-3.7 3.7" />
    </Base>
  );
}

/** Pricing: a price tag. */
export function PricingIcon(props: Props) {
  return (
    <Base {...props}>
      <path d="M3.5 12.2V5a1.5 1.5 0 0 1 1.5-1.5h7.2a1.5 1.5 0 0 1 1.06.44l7.3 7.3a1.5 1.5 0 0 1 0 2.12l-7.2 7.2a1.5 1.5 0 0 1-2.12 0l-7.3-7.3A1.5 1.5 0 0 1 3.5 12.2z" {...SOFT} />
      <path d="M3.5 12.2V5a1.5 1.5 0 0 1 1.5-1.5h7.2a1.5 1.5 0 0 1 1.06.44l7.3 7.3a1.5 1.5 0 0 1 0 2.12l-7.2 7.2a1.5 1.5 0 0 1-2.12 0l-7.3-7.3A1.5 1.5 0 0 1 3.5 12.2z" />
      <circle cx="8.2" cy="8.2" r="1.5" fill="currentColor" stroke="none" />
    </Base>
  );
}

/** Privacy: a shield with a tick. */
export function PrivacyIcon(props: Props) {
  return (
    <Base {...props}>
      <path d="M12 3l7 2.8v5.4c0 4.4-3 8-7 9.8-4-1.8-7-5.4-7-9.8V5.8L12 3z" {...SOFT} />
      <path d="M12 3l7 2.8v5.4c0 4.4-3 8-7 9.8-4-1.8-7-5.4-7-9.8V5.8L12 3z" />
      <path d="M8.8 12.1l2.2 2.2 4.3-4.6" />
    </Base>
  );
}

/** Press: a folded newspaper. */
export function PressIcon(props: Props) {
  return (
    <Base {...props}>
      <path d="M4 5.5A1.5 1.5 0 0 1 5.5 4h10A1.5 1.5 0 0 1 17 5.5V19a1.5 1.5 0 0 0 1.5 1.5h-13A1.5 1.5 0 0 1 4 19V5.5z" {...SOFT} />
      <path d="M17 9h2.5a1 1 0 0 1 1 1v9a1.5 1.5 0 0 1-3 0V5.5A1.5 1.5 0 0 0 16 4H5.5A1.5 1.5 0 0 0 4 5.5V19a1.5 1.5 0 0 0 1.5 1.5h13" />
      <rect x="7" y="7.5" width="6.5" height="4" rx="0.8" fill="currentColor" fillOpacity="0.35" />
      <path d="M7 14.5h6.5M7 17.5h4.5" />
    </Base>
  );
}

/** Feedback: two speech bubbles. */
export function FeedbackIcon(props: Props) {
  return (
    <Base {...props}>
      <path d="M14.5 3.5h-9a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h1v3l3.5-3h4.5a2 2 0 0 0 2-2v-6a2 2 0 0 0-2-2z" {...SOFT} />
      <path d="M14.5 3.5h-9a2 2 0 0 0-2 2v6a2 2 0 0 0 2 2h1v3l3.5-3h4.5a2 2 0 0 0 2-2v-6a2 2 0 0 0-2-2z" />
      <path d="M16.5 9.5h2a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-.5V21l-3-2.5H13a2 2 0 0 1-2-2v-.5" />
      <path d="M7 8.5h6" />
    </Base>
  );
}

/** The raised tile an icon sits on: a pale gradient, a hairline ring and a highlight along its top, lifting a little when its card is hovered. */
export function ContactIconTile({ children }: { children: ReactNode }) {
  return (
    <span className="relative flex size-11 shrink-0 items-center justify-center rounded-[13px] bg-[linear-gradient(180deg,#ffffff_0%,var(--color-accent-soft)_100%)] text-accent shadow-[0_1px_2px_rgb(0_0_0/0.06),0_4px_10px_-4px_rgb(44_106_143/0.25),inset_0_1px_0_rgb(255_255_255)] ring-1 ring-accent/[0.18] transition duration-300 ease-out group-hover:-translate-y-0.5 group-hover:shadow-[0_1px_2px_rgb(0_0_0/0.06),0_8px_16px_-6px_rgb(44_106_143/0.35),inset_0_1px_0_rgb(255_255_255)] group-hover:ring-accent/30 motion-reduce:transition-none">
      {children}
    </span>
  );
}
