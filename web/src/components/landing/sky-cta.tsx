import { ProfilesAvatar } from "@winkfold/avatars/profiles";
import type { ReactNode } from "react";

import { WritMark } from "@/components/ui/logo";
import { Link } from "@/i18n/navigation";

// The closing call to action on every page that has one: a panel on the
// docs page's gradient (pale blue into pale peach) with the Writ mark, a heading, a line, and one or two buttons,
// with illustrated faces (fictional people) floating around its edges.

type Action = { href: string; label: string };

export function SkyCta({ title, sub, primary, secondary }: { title: ReactNode; sub?: string; primary: Action; secondary?: Action }) {
  return (
    <div className={`relative isolate overflow-hidden rounded-3xl bg-[linear-gradient(180deg,#d9edfd_0%,#eef5fb_45%,#fdf1e6_100%)] px-10 py-20 text-center max-md:px-6 max-md:py-14`}>
      <FloatingFaces spots={PANEL_SPOTS} />
      <div className="relative">
        <WritMark withDot className="mx-auto h-11 w-auto" />
        <p className="mx-auto mt-7 max-w-[640px] text-[38px] leading-[1] font-normal tracking-[-0.025em] text-balance text-ink sm:text-[46px] lg:text-[56px]">{title}</p>
        {sub ? <p className="mx-auto mt-4 max-w-[480px] text-[17px] leading-[1.55] text-ink/70">{sub}</p> : null}
        <div className="mt-8 flex flex-wrap items-center justify-center gap-3">
          <PrimaryButton href={primary.href}>{primary.label}</PrimaryButton>
          {secondary ? <SecondaryButton href={secondary.href}>{secondary.label}</SecondaryButton> : null}
        </div>
      </div>
    </div>
  );
}

export function PrimaryButton({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link
      href={href}
      className="press group inline-flex h-12 items-center gap-1.5 rounded-full bg-ink px-6 text-[15px] font-medium tracking-[-0.01em] text-white shadow-[0_8px_20px_-8px_rgb(0_0_0/0.45)] transition-colors hover:bg-ink-soft"
    >
      {children}
      <Arrow className="transition-transform group-hover:translate-x-0.5" />
    </Link>
  );
}

export function SecondaryButton({ href, children }: { href: string; children: ReactNode }) {
  const className =
    "press inline-flex h-12 items-center rounded-full bg-white px-6 text-[15px] font-medium tracking-[-0.01em] text-ink shadow-[0_0_0_1px_rgb(29_29_31/0.08)] transition-shadow hover:shadow-[0_0_0_1px_rgb(29_29_31/0.2)]";
  // A mailto: link is not a page of the site, so it skips the locale.
  return href.startsWith("mailto:") ? (
    <a href={href} className={className}>
      {children}
    </a>
  ) : (
    <Link href={href} className={className}>
      {children}
    </Link>
  );
}

export function Arrow({ className = "" }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={`size-4 ${className}`} fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M3 8h10M9 4l4 4-4 4" />
    </svg>
  );
}

/** Where a floating face sits: its drawing, tint, position and size classes, and how far into its float it starts. */
type FaceSpot = { face: string; tint: string; className: string; delay: number };

// Faces from the "profiles" pack, as on the profile page; the names they
// are drawn for are placeholders and never shown.
const PANEL_SPOTS: FaceSpot[] = [
  { face: "profiles/flower-bob", tint: "#c7d9b0", className: "top-[14%] left-[7%] size-16", delay: 0 },
  { face: "profiles/round-frames", tint: "#d8c6e8", className: "top-[52%] left-[13%] size-12", delay: -2.5 },
  { face: "profiles/silver-bun", tint: "#f4d6be", className: "bottom-[12%] left-[4%] size-14", delay: -5 },
  { face: "profiles/golden-quiff", tint: "#cfe0ee", className: "top-[12%] right-[8%] size-14", delay: -1.5 },
  { face: "profiles/yellow-bow", tint: "#f3e2b3", className: "top-[48%] right-[4%] size-16", delay: -4 },
  { face: "profiles/felt-fedora", tint: "#cde3d6", className: "bottom-[14%] right-[14%] size-12", delay: -6 },
];

/** Faces floating at the given spots, behind the content. Decorative; hidden on small screens. */
function FloatingFaces({ spots }: { spots: FaceSpot[] }) {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 -z-10 max-md:hidden">
      {spots.map((s) => (
        <span key={s.face} className={`face-float absolute ${s.className}`} style={{ animationDelay: `${s.delay}s` }}>
          <span className="block size-full overflow-hidden rounded-full shadow-[0_0_0_3px_rgb(255_255_255/0.85),0_12px_28px_-10px_rgb(20_50_110/0.45)]">
            <ProfilesAvatar name={s.face} avatar={s.face} background={s.tint} size="100%" shape="circle" motion="off" title={false} aria-hidden="true" />
          </span>
        </span>
      ))}
    </div>
  );
}
