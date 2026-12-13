import { useTranslations } from "next-intl";

import { BrandLogo } from "@/components/landing/brand-logos";
import { cn } from "@/lib/cn";
import type { Platform, PostState } from "@/lib/posts/posts";

const tone: Record<PostState, string> = {
  draft: "bg-ink/[0.05] text-ink/70",
  sent_back: "bg-warning/10 text-warning",
  pending: "bg-warning/10 text-warning",
  scheduled: "bg-accent-soft text-accent-deep",
  publishing: "bg-accent-soft text-accent-deep",
  published: "bg-good/10 text-good",
  failed: "bg-bad/10 text-bad",
};

export function PostStateBadge({ state }: { state: PostState }) {
  const t = useTranslations("App.posts.state");
  return <span className={cn("inline-block rounded-full px-2 py-0.5 text-[13.5px] font-medium whitespace-nowrap", tone[state])}>{t(state)}</span>;
}

/** Facebook's or Instagram's own mark, in its brand colour, beside a Page's name. */
export function PlatformMark({ platform, className }: { platform: Platform; className?: string }) {
  const t = useTranslations("App.posts.platform");
  return (
    <span role="img" aria-label={t(platform)} title={t(platform)} className="inline-flex shrink-0">
      <BrandLogo name={platform} className={cn("size-4", platform === "facebook" ? "text-[#0866FF]" : "text-[#FF0069]", className)} />
    </span>
  );
}
