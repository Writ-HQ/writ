import { useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Container } from "@/components/landing/container";
import { Footer } from "@/components/landing/footer";
import { Navbar } from "@/components/landing/header";
import { posts } from "@/content/blog/posts";
import { docs } from "@/content/docs";
import { DOC_SLUGS } from "@/content/docs/nav";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";
import { LEGAL_DOCS, type LegalSlug } from "@/content/legal/types";

import { OnThisPage } from "./on-this-page";
import { SiteSearch, type SearchItem } from "./site-search";

// The layout of the contact and legal pages: under the site's header, a
// bar that stays in sight with the section's name (or tabs) and a search;
// then a column of links, the page, and the page's own sections. Small
// screens put the links behind a button in the bar.

export type NavGroup = { title: string; links: { label: string; href: string; current?: boolean; badge?: string }[] };
export type PageSection = { id: string; label: string };

type Props = {
  /** The bar's left side: plain text, or tabs. */
  bar: ReactNode;
  groups: NavGroup[];
  /** None leaves the page the right-hand column's room. */
  sections: PageSection[];
  /** Every legal page's title, for the search. */
  legal: Record<LegalSlug, string>;
  /** Full width, between the page and the footer. */
  after?: ReactNode;
  children: ReactNode;
};

export function HelpLayout({ bar, groups, sections, legal, after, children }: Props) {
  const t = useTranslations("Help");
  return (
    <>
      <Navbar />
      {/* The bar sticks only within this block, so it glides up and away
          with it, rather than covering the closing band and the footer. */}
      <div>
        {/* The strip above the bar is behind the see-through navbar, so the
            page does not show between its links. */}
        <div className="sticky top-16 z-40 border-b border-line bg-white/95 backdrop-blur-sm before:absolute before:inset-x-0 before:bottom-full before:h-16 before:bg-white">
          <Container className="flex h-[52px] items-center gap-3 lg:gap-6">
            <details className="-ml-1 lg:hidden">
              <summary className="flex size-8 cursor-pointer list-none items-center justify-center rounded-lg [&::-webkit-details-marker]:hidden">
                <span className="sr-only">{t("menu")}</span>
                <svg className="size-[18px] text-ink/60" viewBox="0 0 18 18" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden="true">
                  <path d="M2 4.5h14M2 9h14M2 13.5h14" />
                </svg>
              </summary>
              <div className="absolute inset-x-0 top-full max-h-[calc(100dvh-117px)] overflow-y-auto border-b border-line bg-white px-2 py-6 shadow-[0_24px_40px_-24px_rgb(0_0_0/0.2)] sm:px-5">
                <SideNav groups={groups} />
              </div>
            </details>
            <div className="h-full min-w-0 flex-1">{bar}</div>
            <SiteSearch items={useSearchItems(legal)} />
          </Container>
        </div>
        <Container className="flex lg:gap-16">
          <aside className="hidden w-56 shrink-0 lg:block">
            <div className="sticky top-[117px] max-h-[calc(100dvh-117px)] overflow-y-auto pt-9 pb-8">
              <SideNav groups={groups} />
            </div>
          </aside>
          <main className="min-w-0 flex-1 pt-8 pb-24 lg:pt-10">{children}</main>
          {sections.length > 0 && (
            <aside className="hidden w-[200px] shrink-0 xl:block">
              <div className="sticky top-[117px] max-h-[calc(100dvh-117px)] overflow-y-auto pt-10 pb-8">
                <OnThisPage title={t("onThisPage")} sections={sections} />
              </div>
            </aside>
          )}
        </Container>
      </div>
      {after}
      <Footer />
    </>
  );
}

/** The bar's tabs: pages that belong together, the current one underlined. */
export function HelpTabs({ label, tabs }: { label: string; tabs: NavGroup["links"] }) {
  return (
    <nav
      aria-label={label}
      className="flex h-full gap-7 overflow-x-auto [mask-image:linear-gradient(to_right,black_calc(100%-32px),transparent)] pr-8 [scrollbar-width:none] lg:pl-2 [&::-webkit-scrollbar]:hidden"
    >
      {tabs.map((tab) => (
        <Link
          key={tab.href}
          href={tab.href}
          aria-current={tab.current ? "page" : undefined}
          className={`flex shrink-0 items-center border-b-2 pt-0.5 text-sm tracking-[-0.01em] transition-colors ${tab.current ? "border-accent font-medium text-ink" : "border-transparent text-ink/55 hover:text-ink"}`}
        >
          {tab.label}
        </Link>
      ))}
    </nav>
  );
}

function useSearchItems(legal: Record<LegalSlug, string>): SearchItem[] {
  const t = useTranslations("Landing");
  const tabs = useTranslations("Docs.tabs");
  const locale = useLocale() as Locale;
  const page = (key: "contact" | "manifesto" | "changelog" | "brand" | "security", href: string) => ({ label: t(`footer.${key}`), href });
  return [
    { label: tabs("docs"), href: "/docs" },
    ...DOC_SLUGS.map((slug) => ({ label: docs[locale][slug].title, href: `/docs/${slug}`, note: tabs("docs") })),
    page("contact", "/contact"),
    page("manifesto", "/manifesto"),
    page("changelog", "/changelog"),
    page("brand", "/brand"),
    page("security", "/security"),
    { label: t("nav.features"), href: "/features" },
    { label: t("nav.blog"), href: "/blog" },
    ...posts.map((p) => ({ label: p[locale].title, href: `/blog/${p.slug}`, note: t("nav.blog") })),
    ...LEGAL_DOCS.map((slug) => ({ label: legal[slug], href: `/${slug}` })),
    ...(["q1", "q2", "q3", "q4", "q5", "q6", "q7"] as const).map((q) => ({ label: t(`faq.${q}.q`), href: "/#faq", note: t("footer.help") })),
  ];
}

function SideNav({ groups }: { groups: NavGroup[] }) {
  const t = useTranslations("Help");
  return (
    <nav aria-label={t("pages")} className="flex flex-col gap-7">
      {groups.map(({ title, links }) => (
        <div key={title}>
          <p className="px-3 text-[12.5px] leading-[19px] font-semibold">{title}</p>
          <ul className="mt-2 flex flex-col gap-px">
            {links.map(({ label, href, current, badge }) => (
              <li key={href}>
                <Link
                  href={href}
                  aria-current={current ? "page" : undefined}
                  className={`flex items-center gap-2 rounded-[9px] px-3 py-[7px] text-sm leading-[21px] tracking-[-0.01em] transition-colors ${current ? "bg-accent-soft font-medium text-accent" : "text-ink/65 hover:bg-ink/[0.03] hover:text-ink"}`}
                >
                  {label}
                  {badge && <span className="rounded-full bg-accent-soft px-1.5 py-px text-[10.5px] leading-4 font-medium text-accent">{badge}</span>}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </nav>
  );
}

/** The page's running text. */
export const prose = "text-base leading-7 tracking-[-0.01em] text-ink/[0.74]";

/** A link within it. */
export const textLink = "text-accent underline decoration-accent/40 underline-offset-4 hover:decoration-accent";

/** The page's heading: what it belongs to, its title, and a line about it. */
export function PageHeading({ eyebrow, title, subtitle, action }: { eyebrow: string; title: string; subtitle: string; action?: ReactNode }) {
  return (
    <header>
      <p className="text-[13.5px] leading-5 font-medium text-accent">{eyebrow}</p>
      <div className="mt-2 flex flex-col items-start gap-3 sm:flex-row sm:justify-between sm:gap-6">
        <h1 className="text-[34px] leading-[1.08] font-medium tracking-[-0.04em] text-balance sm:text-[42px]">{title}</h1>
        {action}
      </div>
      <p className="mt-3 text-lg leading-7 tracking-[-0.015em] text-ink/60">{subtitle}</p>
    </header>
  );
}

/** One section, as listed in "On this page". */
export function PageSectionBlock({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section id={id} className="mt-14 scroll-mt-16">
      <h2 className="text-[25px] leading-[31px] font-medium tracking-[-0.03em] text-balance">{title}</h2>
      {children}
    </section>
  );
}
