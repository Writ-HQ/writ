import { useTranslations } from "next-intl";

import { BrandLogo } from "@/components/landing/brand-logos";
import { cn } from "@/lib/cn";
import type { SocialPlatform } from "@/lib/inbox/inbox";

/** Facebook's or Instagram's mark, named for screen readers. */
export function PlatformMark({ platform, className }: { platform: SocialPlatform; className?: string }) {
  const t = useTranslations("App.inbox.platforms");
  return (
    <span role="img" aria-label={t(platform)} title={t(platform)} className={cn("inline-flex shrink-0 text-ink/70", className)}>
      <BrandLogo name={platform} className="size-full" />
    </span>
  );
}

/** The mark and the account's name: "Facebook Page · Riverside Office". */
export function AccountLabel({ platform, name, className }: { platform: SocialPlatform; name: string | null; className?: string }) {
  const t = useTranslations("App.inbox");
  return (
    <span className={cn("inline-flex min-w-0 items-center gap-1.5", className)}>
      <PlatformMark platform={platform} className="size-3.5" />
      <span className="truncate">{name ?? t(`accountKinds.${platform}`)}</span>
    </span>
  );
}
