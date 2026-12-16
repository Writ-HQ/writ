import { Link } from "@/i18n/navigation";
import { cn } from "@/lib/cn";

// One choice of a filter kept in the URL, as a rounded link: the chosen
// one is dark and marked as the current page.
export function FilterChip({ on, href, children }: { on: boolean; href: string; children: React.ReactNode }) {
  return (
    <Link
      href={href}
      aria-current={on ? "page" : undefined}
      className={cn("press flex h-7 items-center rounded-full px-3 text-[14px] font-medium ring-1 ring-line", on ? "bg-ink text-white ring-ink" : "text-ink/75 hover:bg-panel")}
    >
      {children}
    </Link>
  );
}
