import type { ReactNode } from "react";

import { Link } from "@/i18n/navigation";

const variants = {
  solid: "bg-ink text-white hover:bg-ink-soft/85",
  outline: "border border-ink text-ink hover:bg-ink hover:text-white",
  slate: "bg-slate text-white hover:bg-slate/85",
  "outline-light": "border border-ink/30 text-ink hover:border-ink",
  "solid-inverse": "bg-white text-ink hover:bg-white/85",
  "outline-inverse": "border border-white text-white hover:bg-white hover:text-ink",
} as const;

// From the reference: navbar buttons are 32px tall with 4px/16px padding
// and 14px text; the hero button is 48px tall with 12px/20px padding and
// 16px text. Feature sections use a 42px button with 17px text.
const sizes = {
  sm: "h-8 px-4 text-sm leading-[18px]",
  feature: "h-[42px] px-[19px] text-[17px] leading-5",
  md: "h-10 px-5 text-sm",
  lg: "h-12 px-5 text-base leading-[18px]",
} as const;

type Props = {
  children: ReactNode;
  variant?: keyof typeof variants;
  size?: keyof typeof sizes;
  /**
   * Where the button goes, as a path without the locale ("/signup"); the
   * link keeps the visitor's language, or a mailto: link, or a file to download ("/brand/..."). Left out, it renders as a button
   * that does nothing yet.
   */
  href?: string;
  className?: string;
};

// The rounded "pill" button used for every call to action.
export function Pill({ children, variant = "solid", size = "md", href, className = "" }: Props) {
  const classes = `press inline-flex shrink-0 items-center justify-center gap-2 rounded-full font-medium whitespace-nowrap transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink ${variants[variant]} ${sizes[size]} ${className}`;
  if (href?.startsWith("mailto:")) {
    return (
      <a href={href} className={classes}>
        {children}
      </a>
    );
  }
  // A file of the site's own (public/brand), which has no language.
  if (href?.startsWith("/brand/")) {
    return (
      <a href={href} download className={classes}>
        {children}
      </a>
    );
  }
  if (href) {
    return (
      <Link href={href} className={classes}>
        {children}
      </Link>
    );
  }
  return (
    <button type="button" className={classes}>
      {children}
    </button>
  );
}
