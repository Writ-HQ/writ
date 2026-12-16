import type { Metadata } from "next";
import { hasLocale, useTranslations } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ComponentType, ReactNode, SVGProps } from "react";

import { AbuseContact } from "@/components/abuse-contact";
import { ContactIconTile, DemoIcon, FeedbackIcon, PressIcon, PricingIcon, PrivacyIcon, SupportIcon } from "@/components/help/contact-icons";
import { HelpLayout, PageHeading, PageSectionBlock, prose, textLink } from "@/components/help/help-layout";
import { Closing } from "@/components/landing/sections";
import { useStart } from "@/components/landing/start";
import { Mail } from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";
import { legalTitles } from "@/content/legal";
import type { LegalSlug } from "@/content/legal/types";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { mailTo } from "@/lib/contact";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Contact");
  return { title: `${t("metaTitle")} | Writ`, description: t("metaDescription") };
}

type Props = { params: Promise<{ locale: string }> };

// Contact, laid out as a help page (help-layout.tsx). Each card
// opens the visitor's email app with its subject filled in, except the
// demo card, which opens the booking page (/demo). The landing
// page's closing band ends it.
export default async function ContactPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return <ContactView legal={legalTitles(locale)} />;
}

type IconType = ComponentType<SVGProps<SVGSVGElement>>;

const SECTIONS = ["reach", "before", "faster", "replies"] as const;

function ContactView({ legal }: { legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Contact");
  const start = useStart();
  return (
    <HelpLayout
      bar={<p className="flex h-full items-center text-sm font-medium">{t("nav.support")}</p>}
      groups={[
        {
          title: t("nav.support"),
          links: [
            { label: t("nav.contact"), href: "/contact", current: true },
            { label: start.label, href: start.href },
          ],
        },
        {
          title: t("nav.help"),
          links: [
            { label: t("nav.docs"), href: "/docs" },
            { label: t("nav.faq"), href: "/#faq" },
            { label: t("nav.security"), href: "/security" },
            { label: legal.accessibility, href: "/accessibility" },
            { label: legal.privacy, href: "/privacy" },
          ],
        },
      ]}
      sections={SECTIONS.map((id) => ({ id, label: t(`toc.${id}`) }))}
      legal={legal}
      after={<Closing />}
    >
      <ContactBody />
    </HelpLayout>
  );
}

const CARDS = [
  { topic: "demo", icon: DemoIcon },
  { topic: "support", icon: SupportIcon },
  { topic: "sales", icon: PricingIcon },
  { topic: "privacy", icon: PrivacyIcon },
  { topic: "press", icon: PressIcon },
  { topic: "other", icon: FeedbackIcon },
] as const satisfies readonly { topic: string; icon: IconType }[];

/** A card's link: the demo card opens the booking page, the others an email. */
function CardLink({ href, className, children }: { href: string; className: string; children: ReactNode }) {
  if (href.startsWith("mailto:")) {
    return (
      <a href={href} className={className}>
        {children}
      </a>
    );
  }
  return (
    <Link href={href} className={className}>
      {children}
    </Link>
  );
}

function ContactBody() {
  const t = useTranslations("Contact");
  return (
    <>
      <PageHeading eyebrow={t("eyebrow")} title={t("title")} subtitle={t("subtitle")} />

      <section id="reach" aria-label={t("toc.reach")} className="scroll-mt-16">
        <ul className="mt-10 grid gap-4 sm:grid-cols-2">
          {CARDS.map(({ topic: key, icon: Icon }) => (
            <li key={key}>
              <CardLink
                href={key === "demo" ? "/demo" : mailTo(t(`cards.${key}.title`))}
                className="group flex h-full items-start gap-4 rounded-[20px] bg-white p-5 ring-1 ring-ink/[0.08] transition-shadow hover:shadow-[0_8px_24px_-12px_rgb(0_0_0/0.16)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
              >
                <ContactIconTile>
                  <Icon className="size-[22px]" />
                </ContactIconTile>
                <span className="min-w-0 flex-1">
                  <span className="block text-base leading-6 font-medium tracking-[-0.015em]">
                    {t(`cards.${key}.title`)}
                    <svg
                      className="ml-1.5 inline size-4 -translate-x-1 text-accent opacity-0 transition group-hover:translate-x-0 group-hover:opacity-100 motion-reduce:transition-none"
                      viewBox="0 0 16 16"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.4"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M4.5 11.5l7-7M5.5 4.5h6v6" />
                    </svg>
                  </span>
                  <span className="mt-1 block text-sm leading-[21.7px] text-ink/60">{t(`cards.${key}.body`)}</span>
                </span>
              </CardLink>
            </li>
          ))}
        </ul>

        <div className="mt-4 flex flex-wrap items-center gap-x-3 gap-y-4 rounded-[20px] bg-chrome/60 p-5 ring-1 ring-ink/[0.08]">
          <Mail className="size-5 shrink-0 text-accent" />
          <p className="min-w-[200px] flex-1 text-[15px] leading-[22.5px] text-ink/70">
            {t.rich("strip.text", { strong: (chunks) => <strong className="font-medium text-ink">{chunks}</strong> })}
          </p>
          <Pill size="sm" href={mailTo()} className="h-9">
            {t("strip.button")}
          </Pill>
        </div>
      </section>

      <PageSectionBlock id="before" title={t("toc.before")}>
        <p className={`mt-3 ${prose}`}>
          {t.rich("before", {
            faq: (chunks) => (
              <Link href="/#faq" className={textLink}>
                {chunks}
              </Link>
            ),
            docs: (chunks) => (
              <Link href="/docs" className={textLink}>
                {chunks}
              </Link>
            ),
          })}
        </p>
      </PageSectionBlock>

      <PageSectionBlock id="faster" title={t("toc.faster")}>
        <p className={`mt-3 ${prose}`}>{t("faster.intro")}</p>
        <ul className={`mt-4 flex list-disc flex-col gap-2 pl-[22px] marker:text-accent ${prose}`}>
          {(["i1", "i2", "i3", "i4"] as const).map((i) => (
            <li key={i} className="pl-1">
              {t(`faster.${i}`)}
            </li>
          ))}
        </ul>
        <p className={`mt-4 ${prose}`}>{t("faster.leaveOut")}</p>
      </PageSectionBlock>

      <PageSectionBlock id="replies" title={t("toc.replies")}>
        <p className={`mt-3 ${prose}`}>{t("replies")}</p>
        <p className={`mt-4 ${prose}`}>
          {t.rich("privacy", {
            link: (chunks) => (
              <Link href="/privacy" className={textLink}>
                {chunks}
              </Link>
            ),
          })}
        </p>
        <AbuseContact className={`mt-4 ${prose}`} linkClassName="text-ink" />
      </PageSectionBlock>
    </>
  );
}
