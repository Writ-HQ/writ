import { useTranslations } from "next-intl";
import type { ComponentType, ReactNode, SVGProps } from "react";

import {
  BoltSolid,
  BrowserSolid,
  CalendarSolid,
  GlobeSolid,
  KeySolid,
  LayersSolid,
  LedgerSolid,
  LockSolid,
  MapleLeafRed,
  Plus,
  ShieldSolid,
  SignatureSolid,
  StarSolid,
} from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";

import { CampaignBox } from "./campaign-box";
import { Container, SectionTitle } from "./container";
import { CountUp } from "./count-up";
import { PixelEdge } from "./pixel-edge";
import { SkyCta } from "./sky-cta";
import { useStart } from "./start";

type IconType = ComponentType<SVGProps<SVGSVGElement>>;

// Three facts in a row, between hairlines.
export function Stats() {
  const t = useTranslations("Landing.stats");
  const stats: { key: "languages" | "canada" | "place"; icon: IconType }[] = [
    { key: "languages", icon: GlobeSolid },
    { key: "canada", icon: MapleLeafRed },
    { key: "place", icon: LayersSolid },
  ];
  return (
    <Container>
      <dl className="grid border-y border-line sm:grid-cols-3">
        {stats.map(({ key, icon: Icon }) => (
          <div key={key} className="border-line py-10 not-first:border-t sm:px-8 sm:not-first:border-t-0 sm:not-first:border-l sm:first:pl-0">
            <Icon className="h-6 w-6 text-ink" />
            <dt className="sr-only">{t(`${key}.unit`)}</dt>
            <dd className="mt-6">
              <span className="text-[52px] leading-none tracking-[-0.04em] lg:text-[60px]">
                <CountUp value={t(`${key}.value`)} />
              </span>{" "}
              <span className="text-[22px] tracking-[-0.02em]">{t(`${key}.unit`)}</span>
            </dd>
            <dd className="mt-4 max-w-[320px] text-base leading-[22px] text-ink/80">{t(`${key}.note`)}</dd>
          </div>
        ))}
      </dl>
    </Container>
  );
}

// The parts of the product, only those that are built. Measurements from the reference: 128px
// above and below; a 135x138 picture, 24px gap and the heading centred
// beside it; 32px down to a frame with 6% hairlines top and bottom and 32px
// inside; rows of three, 32px between rows and 31px between columns,
// with hairline dividers; each item a 20px title and a 16px/21px
// description, 8px apart, inside 16px of padding.
export function Overview() {
  const t = useTranslations("Landing.overview");
  type Key = "forms" | "automations" | "petitions" | "payments" | "memberships" | "shifts" | "volunteers" | "consent" | "connect";
  // What the walkthrough below does not show; it shows contacts and lists,
  // casework, email, the social inbox, events and tasks.
  const rows: { key: Key; icon: IconType }[][] = [
    [
      { key: "forms", icon: BrowserSolid },
      { key: "automations", icon: BoltSolid },
      { key: "petitions", icon: SignatureSolid },
    ],
    [
      { key: "payments", icon: LedgerSolid },
      { key: "memberships", icon: StarSolid },
      { key: "shifts", icon: CalendarSolid },
    ],
    [
      { key: "volunteers", icon: LayersSolid },
      { key: "consent", icon: ShieldSolid },
      { key: "connect", icon: GlobeSolid },
    ],
  ];
  return (
    <section id="overview" className="py-24 lg:py-32">
      <Container>
        <div className="flex flex-col gap-6 sm:flex-row sm:items-center">
          {/* A box of a campaign's everyday tools (campaign-box.tsx). */}
          <CampaignBox className="h-[120px] w-[120px] shrink-0 sm:h-[150px] sm:w-[150px]" />
          <SectionTitle>
            {t("title1")}
            <br />
            {t("title2")}
          </SectionTitle>
        </div>

        <div className="mt-8 border-y border-black/[0.06] py-8">
          {rows.map((row, r) => (
            <div key={r}>
              {r > 0 && <div aria-hidden="true" className="my-4 hidden h-px bg-black/[0.06] lg:block" />}
              <ul className="-mx-4 grid lg:grid-cols-3">
                {row.map(({ key, icon: Icon }, c) => (
                  <li key={key} className={`border-black/[0.06] max-lg:not-first:border-t lg:px-[15.5px] lg:first:pl-0 lg:last:pr-0 ${c > 0 ? "lg:border-l" : ""}`}>
                    {(() => {
                      // On hover: a soft tile behind, the icon lifts and tilts,
                      // the title nudges right and the text darkens. Still for
                      // people who ask for less motion.
                      const motion = "transition duration-300 ease-out motion-reduce:transition-none motion-reduce:transform-none";
                      const body = (
                        <>
                          <span className="flex items-center gap-2 text-xl leading-[23px]">
                            <Icon className={`h-5 w-5 shrink-0 text-ink ${motion} group-hover:-translate-y-0.5 group-hover:scale-110 group-hover:-rotate-6`} />
                            <span className={`${motion} group-hover:translate-x-0.5`}>{t(`${key}.title`)}</span>
                          </span>
                          <span className={`max-w-[380px] text-base leading-[21px] text-ink/80 ${motion} group-hover:text-ink`}>{t(`${key}.desc`)}</span>
                        </>
                      );
                      const tile = `group flex flex-col gap-2 rounded-2xl p-4 transition-colors duration-300 hover:bg-panel motion-reduce:transition-none`;
                      return <div className={tile}>{body}</div>;
                    })()}
                  </li>
                ))}
              </ul>
              {r === 0 && <div aria-hidden="true" className="h-px bg-black/[0.06] lg:hidden" />}
            </div>
          ))}
        </div>
      </Container>
    </section>
  );
}

// How the data is protected, in a ruled grid of solid black lines, sized
// from the reference: each side is four 164px rows. Left: sky, then the
// heading between two 123px cells, then a 246px cell, then the same three
// cells again. Right: four items, 20px titles and 14px/18px descriptions,
// with dividers inset 40px.
export function Security() {
  const t = useTranslations("Landing.security");
  const items: { key: "isolated" | "canada" | "mfa" | "audit"; icon: IconType }[] = [
    { key: "isolated", icon: LockSolid },
    { key: "canada", icon: MapleLeafRed },
    { key: "mfa", icon: KeySolid },
    { key: "audit", icon: LedgerSolid },
  ];
  // On black: a large heading, then four columns, each a large solid icon
  // over a thin line, a title and a muted sentence. The navbar turns white
  // over it (data-nav-dark-section, nav-watch.tsx), and its bottom edge
  // dissolves into the page in flickering squares (pixel-edge.tsx).
  return (
    <>
    <section id="security" data-nav-dark-section="" className="bg-ink py-24 text-white lg:py-36">
      <Container>
        <h2 className="max-w-[900px] text-[44px] leading-[1.02] font-normal tracking-[-0.035em] sm:text-[64px] lg:text-[88px]">
          {t("title1")}
          <br />
          {t("title2")}
        </h2>
        <ul className="mt-20 grid gap-x-8 gap-y-16 sm:grid-cols-2 lg:mt-36 lg:grid-cols-4 xl:gap-x-12">
          {items.map(({ key, icon: Icon }) => (
            <li key={key}>
              <Icon className="h-14 w-14 lg:h-16 lg:w-16" />
              <div className="mt-8 border-t border-white/20 pt-8">
                <h3 className="text-[24px] leading-[28px] font-normal tracking-[-0.02em] text-balance">{t(`${key}.title`)}</h3>
                <p className="mt-4 max-w-[340px] text-base leading-[22px] text-white/55">{t(`${key}.desc`)}</p>
              </div>
            </li>
          ))}
        </ul>
      </Container>
    </section>
    {/* The black dissolving into the page below, as under the walkthrough. */}
    <PixelEdge />
    </>
  );
}

// Questions and answers, sized from the reference: a 416px column, 64px
// gap; a 32px medium heading; 20px medium questions with 24px above and
// below, between solid black lines. Native disclosure elements sharing one
// name, so opening an answer closes the one that was open; they open
// and close without JavaScript and are announced correctly by screen
// readers.
export function Faq() {
  const t = useTranslations("Landing.faq");
  const questions = ["q1", "q2", "q3", "q4", "q5", "q6", "q7"] as const;
  return (
    <FaqBlock
      id="faq"
      title={
        <>
          {t("title1")}
          <br />
          {t("title2")}
        </>
      }
      subtitle={t("subtitle")}
      cta={{ href: "/contact", label: t("cta") }}
      items={questions.map((q) => ({ q: t(`${q}.q`), a: t(`${q}.a`) }))}
    />
  );
}

/** The FAQ's layout, shared with the use-case pages. */
export function FaqBlock({
  id,
  title,
  subtitle,
  cta,
  items,
}: {
  id?: string;
  title: ReactNode;
  subtitle?: string;
  cta?: { href: string; label: string };
  items: { q: string; a: string }[];
}) {
  return (
    <section id={id} className="py-24 lg:py-32">
      <Container>
        <div className="grid gap-10 lg:grid-cols-[416px_1fr] lg:gap-16">
          <div className="flex flex-col items-start gap-8 lg:py-8">
            <h2 className="text-[32px] leading-[35px] font-medium tracking-[-0.64px]">{title}</h2>
            {subtitle ? <p className="text-base leading-[21px]">{subtitle}</p> : null}
            {cta ? (
              <Pill variant="outline" size="sm" className="h-9" href={cta.href}>
                {cta.label}
              </Pill>
            ) : null}
          </div>
          <div className="faq-list">
            {items.map(({ q, a }) => (
              <details key={q} name="faq" className="faq-item group border-b border-ink last:border-0">
                <summary className="flex cursor-pointer list-none items-center justify-between gap-4 py-6 text-xl leading-[23px] font-medium [&::-webkit-details-marker]:hidden">
                  {q}
                  <Plus className="h-3 w-3 shrink-0 transition-transform group-open:rotate-45" strokeWidth={2.5} />
                </summary>
                <p className="max-w-[680px] pb-6 text-base leading-[21px] text-ink/80">{a}</p>
              </details>
            ))}
          </div>
        </div>
      </Container>
    </section>
  );
}

export function Closing({ demoHref = "/demo" }: { demoHref?: string }) {
  const t = useTranslations("Landing.closing");
  const start = useStart();
  return (
    <section className="py-20 max-md:py-14">
      <Container>
        <SkyCta
          title={
            <>
              {t("title1")}
              <br />
              {t("title2")}
            </>
          }
          primary={start}
          secondary={{ href: demoHref, label: t("demo") }}
        />
      </Container>
    </section>
  );
}
