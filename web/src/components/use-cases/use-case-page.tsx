import { useLocale, useTranslations } from "next-intl";
import type { ComponentType, ReactNode, SVGProps } from "react";

import { CasePicture, ConsentPicture, MailingPicture, RolesPicture } from "@/components/features/spotlights";
import { ContactsPanel } from "@/components/landing/live-mocks";
import { Card } from "@/components/landing/mocks";
import { MockReveal } from "@/components/landing/mock-reveal";
import { BuiltForCards } from "@/components/landing/built-for";
import { Container, SectionTitle } from "@/components/landing/container";
import { FluidDashboard } from "@/components/landing/fluid-dashboard";
import { FaqBlock } from "@/components/landing/sections";
import { Arrow, SkyCta } from "@/components/landing/sky-cta";
import { useStart } from "@/components/landing/start";
import {
  BoltSolid,
  BriefcaseSolid,
  BuildingSolid,
  CalendarSolid,
  ChatSolid,
  ClipboardSolid,
  GlobeSolid,
  HomeSolid,
  LedgerSolid,
  ListSolid,
  MailSolid,
  PhoneSolid,
  ShieldSolid,
  SignatureSolid,
  StarSolid,
  UsersSolid,
} from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";
import { useCases, type Icon, type UseCaseSlug } from "@/content/use-cases";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";

// A use-case page, one per kind of organisation, in this order: a hero
// like the features page's over the dashboard, four facts, the features as
// four cards on grainy blue skies (three with a mock-up each, the fourth two
// rows of words scrolling sideways), six everyday jobs,
// questions and answers, the other kinds, and the closing panel (SkyCta).
// Cards sit on the landing page's pastel skies. The words are in
// src/content/use-cases.ts; every name in a mock-up is fictional.

const ICONS: Record<Icon, ComponentType<SVGProps<SVGSVGElement>>> = {
  briefcase: BriefcaseSolid,
  users: UsersSolid,
  chat: ChatSolid,
  mail: MailSolid,
  clipboard: ClipboardSolid,
  calendar: CalendarSolid,
  list: ListSolid,
  shield: ShieldSolid,
  signature: SignatureSolid,
  globe: GlobeSolid,
  building: BuildingSolid,
  star: StarSolid,
  ledger: LedgerSolid,
  phone: PhoneSolid,
  bolt: BoltSolid,
  home: HomeSolid,
};

const wrap = "mx-auto w-full max-w-[1440px] px-6 md:px-10 xl:px-[72px]";
const eyebrow = "text-[14px] font-medium text-accent";
const h2 = "mt-3 text-[clamp(30px,3.4vw,48px)] leading-[1.06] font-medium tracking-[-0.04em] text-balance text-ink";
// The homepage's pictures beside the features they show; null draws Mock.
const PICTURES: Record<UseCaseSlug, (ComponentType | null)[]> = {
  offices: [CasePicture, ConsentPicture, ContactsPanel],
  campaigns: [RolesPicture, MailingPicture, null],
  advocacy: [null, null, RolesPicture],
  charities: [RolesPicture, null, ConsentPicture],
  businesses: [ContactsPanel, null, null],
};

export function UseCasePage({ slug }: { slug: UseCaseSlug }) {
  const locale = useLocale() as Locale;
  const t = useTranslations("UseCases");
  const start = useStart();
  const uc = useCases[slug];
  const text = uc[locale];
  const primary = uc.cta === "contact" ? { href: "/contact", label: t("talkToUs") } : start;
  // "Talk to us" already goes to the contact page, so a demo button would repeat it.
  const secondary = uc.cta === "start" ? { href: "/contact", label: t("demo") } : undefined;

  return (
    <div className="bg-white text-ink">
      {/* Hero, as on the features page: pulled up by the navbar's height, so the sky runs behind it. */}
      <section className="-mt-16 bg-[linear-gradient(#b5daee_0%,#d3e9f5_40%,#fdf1e7_76%,#ffffff_100%)] pt-16">
        <Container className="flex flex-col items-center pt-20 text-center lg:pt-24">
          <p className="inline-flex h-8 items-center gap-2 rounded-full bg-white/60 pr-3.5 pl-2.5 text-[13px] font-medium">
            <span className="font-serif text-[17px] leading-none font-normal tracking-[-0.01em]">Writ</span>
            <span aria-hidden="true" className="text-ink/40">
              ×
            </span>
            {text.badge}
          </p>
          <h1 className="mt-6 max-w-[920px] text-[44px] leading-[1.03] font-normal tracking-[-0.04em] text-balance sm:text-[60px] lg:text-[76px]">{text.title}</h1>
          <p className="mt-6 max-w-[600px] text-lg leading-7 text-balance text-ink/65">{text.sub}</p>
          <div className="mt-9 flex flex-wrap justify-center gap-3">
            <Pill size="lg" href={primary.href}>
              {primary.label}
            </Pill>
            {secondary ? (
              <Pill variant="solid-inverse" size="lg" href={secondary.href} className="ring-1 ring-ink/10">
                {secondary.label}
              </Pill>
            ) : null}
          </div>
        </Container>
        {/* The dashboard, as on the home page, rising into a box tinted like the badge, and drifting. */}
        <Container className="mt-16 pb-24">
          <div aria-hidden="true" className="rounded-[24px] bg-white/60 p-3 sm:p-6 lg:p-10">
            <div className="dash-rise">
              <FluidDashboard />
            </div>
          </div>
        </Container>
      </section>

      {/* Facts */}
      <section className="py-20 max-md:py-14">
        <div className={wrap}>
          <div className="grid gap-px overflow-hidden bg-[rgb(29_29_31/0.07)] shadow-[0_0_0_1px_rgb(29_29_31/0.07)] sm:grid-cols-2 lg:grid-cols-4">
            {text.stats.map(([figure, label]) => (
              <div key={label} className="bg-white px-7 py-8">
                <p className="text-[40px] leading-none font-medium tracking-[-0.045em] tabular-nums">{figure}</p>
                <p className="mt-3 text-[15px] leading-[1.45] text-ink/60">{label}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* Features: a heading with a button beside it, then two cards a row,
          each a grainy blue sky holding a mock-up, with its title and words
          under it. The scrolling words are the fourth card. */}
      <section className="py-20 lg:py-28">
        <Container>
          <div className="flex flex-col items-start gap-8 lg:flex-row lg:items-end lg:justify-between">
            <div>
              <p className="inline-flex h-9 items-center rounded-[10px] bg-white px-3.5 text-[15px] shadow-[0_1px_2px_rgb(0_0_0/0.05)] ring-1 ring-ink/10">{t("features.eyebrow")}</p>
              <SectionTitle className="mt-7 max-w-[640px]">{t("features.title")}</SectionTitle>
            </div>
            <Pill size="lg" href={primary.href} className="shrink-0">
              {primary.label}
            </Pill>
          </div>

          <div className="mt-14 grid gap-x-10 gap-y-14 lg:mt-20 lg:grid-cols-2">
            {text.features.map((f, i) => {
              const Picture = PICTURES[slug][i];
              return (
                <article key={f.eyebrow} className="min-w-0">
                  <Panel n={i}>
                    {Picture === ContactsPanel ? (
                      // It fills the sky itself (absolute, inset 0).
                      <ContactsPanel />
                    ) : (
                      <div className="flex w-full justify-center px-6 py-10 sm:px-12">
                        <MockReveal className="flex w-full justify-center">{Picture ? <Picture /> : <Mock title={f.mock.title} rows={f.mock.rows} />}</MockReveal>
                      </div>
                    )}
                  </Panel>
                  <CardText title={f.title} body={f.body}>
                    <Link href={uc.featureLinks[i] ?? "/features"} className="group mt-5 inline-flex items-center gap-1.5 text-[15px] font-medium">
                      {f.link}
                      <Arrow className="transition-transform group-hover:translate-x-0.5" />
                    </Link>
                  </CardText>
                </article>
              );
            })}

            <article className="min-w-0">
              <Panel n={3}>
                <div className="flex w-full flex-col gap-3 [mask-image:linear-gradient(90deg,transparent,black_12%,black_88%,transparent)]">
                  {text.marquee.rows.map((row, r) => (
                    <div key={r} className="w-full overflow-hidden">
                      <div className="flex w-max animate-marquee gap-2 motion-reduce:animate-none" style={{ animationDuration: "40s", animationDirection: r === 1 ? "reverse" : "normal" }}>
                        {[...row, ...row].map((word, w) => (
                          <span key={w} className="inline-flex h-11 items-center rounded-full bg-white px-5 text-[15px] whitespace-nowrap shadow-[0_1px_2px_rgb(24_39_75/0.06),0_6px_16px_-8px_rgb(24_39_75/0.25)]">
                            {word}
                          </span>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              </Panel>
              <CardText title={text.marquee.title} body={text.marquee.body} />
            </article>
          </div>
        </Container>
      </section>

      {/* Everyday jobs, as the home page's list of what Writ does */}
      <section className="py-20 max-md:py-14">
        <Container>
          <div className="max-w-[720px]">
            <p className={eyebrow}>{text.jobs.eyebrow}</p>
            <h2 className={h2}>{text.jobs.title}</h2>
          </div>
          <div className="mt-10">
            {[text.jobs.cards.slice(0, 3), text.jobs.cards.slice(3)].map((row, r) => (
              <div key={r}>
                {r > 0 && <div aria-hidden="true" className="my-4 hidden h-px bg-black/[0.06] lg:block" />}
                <ul className="-mx-4 grid lg:grid-cols-3">
                  {row.map((c, col) => {
                    const Glyph = ICONS[uc.icons[r * 3 + col] ?? "star"];
                    // On hover, as on the home page: a soft tile behind, the
                    // icon lifts and tilts, the title nudges right and the
                    // text darkens. Still for people who ask for less motion.
                    const motion = "transition duration-300 ease-out motion-reduce:transition-none motion-reduce:transform-none";
                    return (
                      <li key={c.title} className={`border-black/[0.06] max-lg:not-first:border-t lg:px-[15.5px] lg:first:pl-0 lg:last:pr-0 ${col > 0 ? "lg:border-l" : ""}`}>
                        <div className="group flex flex-col gap-2 rounded-2xl p-4 transition-colors duration-300 hover:bg-panel motion-reduce:transition-none">
                          <span className="flex items-center gap-2 text-xl leading-[23px]">
                            <Glyph className={`h-5 w-5 shrink-0 text-ink ${motion} group-hover:-translate-y-0.5 group-hover:scale-110 group-hover:-rotate-6`} />
                            <span className={`${motion} group-hover:translate-x-0.5`}>{c.title}</span>
                          </span>
                          <span className={`max-w-[380px] text-base leading-[21px] text-ink/80 ${motion} group-hover:text-ink`}>{c.desc}</span>
                        </div>
                      </li>
                    );
                  })}
                </ul>
                {r === 0 && <div aria-hidden="true" className="h-px bg-black/[0.06] lg:hidden" />}
              </div>
            ))}
          </div>
        </Container>
      </section>

      {/* Questions, as on the home page */}
      <FaqBlock title={t("faqTitle")} cta={secondary ?? primary} items={text.faq} />

      {/* The other kinds, as the home page's row of skies, under a heading like the jobs' */}
      <section className="py-20 max-md:py-14">
        <Container>
          <div className="max-w-[720px]">
            <p className={eyebrow}>{t("others.eyebrow")}</p>
            <h2 className={h2}>{t("others.title")}</h2>
          </div>
          <BuiltForCards except={slug} grainy className="mt-10" />
        </Container>
      </section>

      {/* Closing */}
      <section className="pt-4 pb-20 max-md:pb-14">
        <div className={wrap}>
          <SkyCta title={text.closing.title} sub={text.closing.sub} primary={primary} secondary={secondary} />
        </div>
      </section>
    </div>
  );
}

const GRAINS = ["bg-grain-1", "bg-grain-2", "bg-grain-3", "bg-grain-4"];

/** A card's sky: grainy blue, rounded, with a short white bar at the top as on a phone's sheet. Decoration: screen readers skip it. */
function Panel({ n, children }: { n: number; children: ReactNode }) {
  return (
    <div aria-hidden="true" className={`${GRAINS[n % GRAINS.length]} relative flex min-h-[360px] items-center justify-center overflow-hidden rounded-[28px] sm:aspect-[1.39] sm:min-h-0`}>
      <span className="absolute top-4 left-1/2 flex h-[3px] w-[52px] -translate-x-1/2 overflow-hidden rounded-full bg-white/35">
        <span className="w-[60%] rounded-full bg-white" />
      </span>
      {children}
    </div>
  );
}

/** A card's title and words under its sky. */
function CardText({ title, body, children }: { title: string; body: string; children?: ReactNode }) {
  return (
    <div className="mt-7 px-1">
      <h3 className="text-[28px] leading-[1.1] font-normal tracking-[-0.03em] text-balance sm:text-[32px]">{title}</h3>
      <p className="mt-3 max-w-[540px] text-[17px] leading-[26px] text-ink/60">{body}</p>
      {children}
    </div>
  );
}

function Chip({ children }: { children: ReactNode }) {
  return <span className="shrink-0 rounded-full bg-accent-soft px-2 py-0.5 text-[11px] font-medium text-accent ring-1 ring-accent/10">{children}</span>;
}

/** A card of labelled rows standing in for a screen of Writ, framed like the home page's mock-ups. */
function Mock({ title, rows }: { title: string; rows: { label: string; value: string; chip?: string }[] }) {
  return (
    <Card className="w-full max-w-[440px] overflow-hidden">
      <div className="flex items-center justify-between border-b border-black/[0.06] px-5 py-3.5">
        <p className="text-[13px] font-medium tracking-[-0.01em]">{title}</p>
        <span className="flex gap-1" aria-hidden="true">
          <span className="size-1.5 rounded-full bg-ink/15" />
          <span className="size-1.5 rounded-full bg-ink/15" />
          <span className="size-1.5 rounded-full bg-ink/15" />
        </span>
      </div>
      <ul className="px-2 py-2">
        {rows.map((r, i) => (
          <li key={r.label} className="flex items-center gap-3 rounded-[6px] px-3 py-3 text-[14px] even:bg-black/[0.02]">
            <span className={`size-2 shrink-0 rounded-full ${DOTS[i % DOTS.length]}`} />
            <span className="min-w-0 flex-1 truncate font-medium tracking-[-0.01em]">{r.label}</span>
            <span className="shrink-0 text-ink/55">{r.value}</span>
            {r.chip ? <Chip>{r.chip}</Chip> : null}
          </li>
        ))}
      </ul>
    </Card>
  );
}

const DOTS = ["bg-[#4f86b0]", "bg-[#d99a4e]", "bg-[#6aa37a]", "bg-[#9a7fc7]"];

