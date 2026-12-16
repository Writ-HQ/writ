import { useTranslations } from "next-intl";
import type { ComponentType, ReactNode, SVGProps } from "react";

import {
  ArrowRight,
  BriefcaseSolid,
  BuildingSolid,
  ChatSolid,
  ChevronDown,
  LayersSolid,
  LedgerSolid,
  ListSolid,
  LockSolid,
  MailSolid,
  NewspaperSolid,
  ShieldSolid,
  UsersSolid,
} from "@/components/ui/icons";
import { WritMark } from "@/components/ui/logo";
import { Pill } from "@/components/ui/pill";
import { Link } from "@/i18n/navigation";

import { Glide } from "./glide";
import { NavWatch } from "./nav-watch";
import { PhoneMenu } from "./phone-menu";
import { useStart } from "./start";

type MenuItem = {
  label: string;
  desc?: string;
  /** An anchor on this page. Items without one are not wired up yet. */
  href?: string;
  icon?: ComponentType<SVGProps<SVGSVGElement>>;
};

// One entry in a menu: an 18px solid icon, like the rest of the site, and
// a 15px medium label, 12px apart, in a row that turns pale
// grey on hover.
// Descriptions show only in the small-screen menu, where there is no card.
function MenuEntry({ item, compact = true }: { item: MenuItem; compact?: boolean }) {
  const Icon = item.icon;
  const body = (
    <>
      {Icon && (
        <Icon className="h-[18px] w-[18px] shrink-0 text-ink" />
      )}
      <span>
        <span className="block text-[15px] leading-5 font-medium">{item.label}</span>
        {!compact && item.desc && <span className="mt-0.5 block text-[12px] leading-snug text-muted">{item.desc}</span>}
      </span>
    </>
  );
  // The hover background is the list's shared highlight (glide.tsx).
  const classes = "relative flex w-full items-center gap-3 rounded-[8px] px-2.5 py-2 text-left";
  return item.href ? (
    <Link href={item.href} className={classes} data-glide>
      {body}
    </Link>
  ) : (
    <button type="button" className={classes} data-glide>
      {body}
    </button>
  );
}

const ArrowUpRight = (p: SVGProps<SVGSVGElement>) => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...p}>
    <path d="M7 17 17 7M8 7h9v9" />
  </svg>
);

// Skies for the cards beside the menus: dusk (Product), day (Solutions)
// and dawn (Company). Muted, so none reads as a party colour.
const SKIES = {
  dusk: [
    "linear-gradient(to top, rgb(16 28 26 / 0.92), rgb(16 28 26 / 0.25) 38%, transparent 55%)",
    "radial-gradient(ellipse 70% 28% at 78% 58%, rgb(214 160 170 / 0.75), transparent 70%)",
    "radial-gradient(ellipse 60% 22% at 22% 72%, rgb(196 150 166 / 0.6), transparent 70%)",
    "radial-gradient(ellipse 80% 30% at 50% 46%, rgb(236 222 222 / 0.85), transparent 70%)",
    "linear-gradient(rgb(104 104 150), rgb(160 140 172) 35%, rgb(214 190 196) 55%, rgb(60 72 70) 80%, rgb(28 40 38))",
  ],
  day: [
    "linear-gradient(to top, rgb(18 40 60 / 0.85), rgb(18 40 60 / 0.2) 38%, transparent 55%)",
    "radial-gradient(ellipse 70% 26% at 74% 40%, rgb(255 255 255 / 0.8), transparent 70%)",
    "radial-gradient(ellipse 60% 20% at 24% 58%, rgb(255 255 255 / 0.6), transparent 70%)",
    "linear-gradient(rgb(92 150 204), rgb(140 190 230) 40%, rgb(190 220 240) 60%, rgb(60 96 122) 82%, rgb(24 44 60))",
  ],
  dawn: [
    "linear-gradient(to top, rgb(40 30 24 / 0.9), rgb(40 30 24 / 0.2) 38%, transparent 55%)",
    "radial-gradient(ellipse 70% 26% at 70% 60%, rgb(250 214 170 / 0.8), transparent 70%)",
    "radial-gradient(ellipse 60% 22% at 26% 48%, rgb(244 226 206 / 0.7), transparent 70%)",
    "linear-gradient(rgb(120 132 160), rgb(196 176 170) 38%, rgb(236 204 168) 58%, rgb(92 80 68) 82%, rgb(40 32 26))",
  ],
} as const;

export type MenuCard = { caption: string; sky: keyof typeof SKIES; href?: string };

// The card beside a menu: a sky with a caption, as in the reference's
// announcement card. A link when it has somewhere to go.
function FeatureCard({ caption, sky, href }: MenuCard) {
  const classes = "group/card relative flex h-[277px] w-[242px] shrink-0 flex-col justify-between overflow-hidden rounded-[6px] p-4 text-left text-white";
  const style = { backgroundImage: SKIES[sky].join(",") };
  const body = (
    <>
      <ArrowUpRight className="ml-auto h-6 w-6 transition-transform group-hover/card:translate-x-0.5 group-hover/card:-translate-y-0.5" />
      <span className="max-w-[200px] text-base leading-[21px] font-medium">{caption}</span>
    </>
  );
  return href ? (
    <Link href={href} className={classes} style={style}>
      {body}
    </Link>
  ) : (
    <button type="button" className={classes} style={style}>
      {body}
    </button>
  );
}

// A menu that opens on hover and on keyboard focus, without JavaScript: a
// white panel with a 220px column of entries and a card beside it.
// Beside the card the entries spread out to its full height.
function Dropdown({ label, items, card }: { label: string; items: MenuItem[]; card?: MenuCard }) {
  return (
    <div className="group relative">
      <button
        type="button"
        aria-haspopup="true"
        className="flex h-16 items-center gap-1 px-2.5 text-sm leading-[14px] font-semibold whitespace-nowrap max-xl:px-2 text-ink transition-colors in-data-nav-dark:text-white"
      >
        {label}
        <ChevronDown className="h-3 w-3 transition-transform group-focus-within:rotate-180 group-hover:rotate-180" />
      </button>
      <div className="invisible absolute top-full -left-2.5 -mt-3 translate-y-1 opacity-0 transition-all duration-150 group-focus-within:visible group-focus-within:translate-y-0 group-focus-within:opacity-100 group-hover:visible group-hover:translate-y-0 group-hover:opacity-100">
        <div className="flex gap-3 rounded-[20px] bg-white p-3 shadow-[0_0_0_1px_rgb(0_0_0/0.04),0_24px_48px_-16px_rgb(0_0_0/0.18),0_8px_16px_-8px_rgb(0_0_0/0.08)]">
          <Glide className={`flex w-[220px] flex-col gap-0.5 ${card ? "justify-between" : "py-0.5"}`}>
            {items.map((item) => (
              <MenuEntry key={item.label} item={item} />
            ))}
          </Glide>
          {card && <FeatureCard {...card} />}
        </div>
      </div>
    </div>
  );
}

// A navbar link with no menu of its own.
function NavLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link href={href} className="flex h-16 items-center px-2.5 text-sm leading-[14px] font-semibold whitespace-nowrap max-xl:px-2 text-ink transition-colors in-data-nav-dark:text-white">
      {children}
    </Link>
  );
}

// A menu's entries in the small-screen menu, under its name.
function PhoneGroup({ label, items }: { label: string; items: MenuItem[] }) {
  return (
    <div className="border-b border-line py-2">
      <p className="px-2.5 pb-1 text-[11px] font-medium text-muted uppercase">{label}</p>
      <Glide>
        {items.map((item) => (
          <MenuEntry key={item.label} item={item} />
        ))}
      </Glide>
    </div>
  );
}

function useMenus() {
  const t = useTranslations("Landing");
  const useCases: MenuItem[] = [
    { label: t("builtFor.offices.title"), href: "/use-cases/offices", icon: BriefcaseSolid },
    { label: t("builtFor.campaigns.title"), href: "/use-cases/campaigns", icon: UsersSolid },
    { label: t("builtFor.advocacy.title"), href: "/use-cases/advocacy", icon: ChatSolid },
    { label: t("builtFor.charities.title"), href: "/use-cases/charities", icon: LayersSolid },
    { label: t("builtFor.businesses.title"), href: "/use-cases/businesses", icon: BuildingSolid },
  ];
  const company: MenuItem[] = [
    { label: t("nav.manifesto"), href: "/manifesto", icon: LedgerSolid },
    { label: t("nav.blog"), href: "/blog", icon: NewspaperSolid },
    { label: t("footer.changelog"), href: "/changelog", icon: ListSolid },
    { label: t("nav.contact"), href: "/contact", icon: MailSolid },
    { label: t("nav.security"), href: "/security", icon: ShieldSolid },
    { label: t("nav.privacy"), href: "/privacy", icon: LockSolid },
  ];
  return { useCases, company };
}

export function AnnouncementBar() {
  const t = useTranslations("Landing.announcement");
  // The link is left out on phones, where the bar shows the text alone.
  return (
    <div className="bg-ink text-white">
      <div className="mx-auto flex min-h-10 max-w-[1440px] flex-wrap items-center justify-center gap-x-2 px-5 py-2 text-center text-sm leading-[21px] font-medium">
        <span>{t("text")}</span>
        <Link href="/demo" className="hidden items-center gap-1 font-medium sm:inline-flex underline-offset-4 hover:underline">
          {t("cta")}
          <ArrowRight className="h-3.5 w-3.5" />
        </Link>
      </div>
    </div>
  );
}

// A blur that is strongest at the top edge and fades to nothing at the
// bottom: eight stacked layers, each blurring twice as much as the one
// below it, each masked to an overlapping band of the height.
const blurLayers = [0.078125, 0.15625, 0.3125, 0.625, 1.25, 2.5, 5, 10].map((px, i) => {
  const band = (n: number) => `${n * 12.5}%`;
  const stops =
    i === 0
      ? `transparent 0%, #000 ${band(1)}, #000 ${band(2)}, transparent ${band(3)}`
      : i === 6
        ? `transparent ${band(6)}, #000 ${band(7)}, #000 100%`
        : i === 7
          ? `transparent ${band(7)}, #000 100%`
          : `transparent ${band(i)}, #000 ${band(i + 1)}, #000 ${band(i + 2)}, transparent ${band(i + 3)}`;
  const mask = `linear-gradient(to top, ${stops})`;
  return { blur: `blur(${px}px)`, mask, z: i + 1 };
});

function ProgressiveBlur() {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0">
      {blurLayers.map(({ blur, mask, z }) => (
        <div
          key={z}
          className="absolute inset-0"
          style={{ zIndex: z, backdropFilter: blur, WebkitBackdropFilter: blur, maskImage: mask, WebkitMaskImage: mask }}
        />
      ))}
    </div>
  );
}

export function Navbar() {
  const t = useTranslations("Landing.nav");
  const start = useStart();
  const menus = useMenus();

  // Transparent and borderless: the hero's sky runs up behind it, and the
  // page blurs progressively as it scrolls underneath. While a black
  // section is under it (data-nav-dark on <html>, set by nav-watch.tsx),
  // its words, logo and buttons turn white; its menus stay as they are.
  // It slides up out of view once the footer reaches it (nav-watch.tsx).
  return (
    <header className="sticky top-0 z-50 h-16 bg-white/[0.02] transition-[translate,opacity] duration-300 ease-out motion-reduce:transition-none in-data-nav-hidden:pointer-events-none in-data-nav-hidden:-translate-y-full in-data-nav-hidden:opacity-0">
      <NavWatch />
      <ProgressiveBlur />
      <div className="relative z-10 mx-auto flex h-16 max-w-[1440px] items-center gap-4 px-5 sm:gap-10 sm:px-8 lg:gap-4 xl:gap-10 lg:px-16">
        <Link href="/" aria-label={t("home")} className="flex items-center gap-2 text-ink transition-colors in-data-nav-dark:text-white">
          <WritMark withDot className="h-[22px] w-auto" />
        </Link>

        <nav aria-label={t("menu")} className="hidden items-center gap-0 lg:flex xl:gap-4 [&:has(>div:hover)>a]:text-ink/45 [&:has(>div:hover)>div:not(:hover)>button]:text-ink/45 [&:has(>div:focus-within)>a]:text-ink/45 [&:has(>div:focus-within)>div:not(:focus-within)>button]:text-ink/45 in-data-nav-dark:[&:has(>div:hover)>a]:text-white/45 in-data-nav-dark:[&:has(>div:hover)>div:not(:hover)>button]:text-white/45 in-data-nav-dark:[&:has(>div:focus-within)>a]:text-white/45 in-data-nav-dark:[&:has(>div:focus-within)>div:not(:focus-within)>button]:text-white/45">
          <Dropdown label={t("useCases")} items={menus.useCases} card={{ caption: t("useCasesCard"), sky: "day", href: "/#built-for" }} />
          <NavLink href="/features">{t("features")}</NavLink>
          <Dropdown label={t("company")} items={menus.company} card={{ caption: t("companyCard"), sky: "dawn", href: "/manifesto" }} />
          <NavLink href="/docs">{t("docs")}</NavLink>
        </nav>

        <div className="ml-auto flex items-center gap-2">
          <Link href="/login" className="press hidden h-8 items-center rounded-full px-4 text-sm whitespace-nowrap leading-[18px] font-medium transition-colors hover:bg-ink/5 md:inline-flex lg:max-xl:px-2 in-data-nav-dark:text-white in-data-nav-dark:hover:bg-white/10">
            {t("login")}
          </Link>
          <Pill variant="outline" size="sm" href="/demo" className="max-md:hidden in-data-nav-dark:border-white in-data-nav-dark:text-white in-data-nav-dark:hover:bg-white in-data-nav-dark:hover:text-ink">
            {t("demo")}
          </Pill>
          <Pill size="sm" href={start.href} className="in-data-nav-dark:bg-white in-data-nav-dark:text-ink in-data-nav-dark:hover:bg-white/85">
            {start.label}
          </Pill>

          {/* Small screens: the same links in a disclosure. */}
          <PhoneMenu label={t("menu")}>
            <PhoneGroup label={t("useCases")} items={menus.useCases} />
            <div className="border-b border-line py-2">
              <Glide>
                <MenuEntry item={{ label: t("features"), href: "/features", icon: LayersSolid }} />
              </Glide>
            </div>
            <PhoneGroup label={t("company")} items={menus.company} />
            <div className="py-2">
              <Glide>
                <MenuEntry item={{ label: t("docs"), href: "/docs", icon: LedgerSolid }} />
              </Glide>
            </div>
            <div className="flex items-center justify-end gap-3 pt-3">
              <div className="flex gap-2">
                <Link href="/login" className="inline-flex items-center text-[13px] font-medium">
                  {t("login")}
                </Link>
                <Pill variant="outline" size="sm" href="/demo">
                  {t("demo")}
                </Pill>
              </div>
            </div>
          </PhoneMenu>
        </div>
      </div>
    </header>
  );
}
