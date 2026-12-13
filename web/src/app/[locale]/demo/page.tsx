import type { Metadata } from "next";
import { hasLocale, useTranslations } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { CalBooking } from "@/components/demo/cal-booking";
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
  const t = await getTranslations("Demo");
  return { title: `${t("metaTitle")} — Writ`, description: t("metaDescription") };
}

type Props = { params: Promise<{ locale: string }> };

// Book a demo, laid out as a help page like Contact: a 30-minute call
// booked on the Writ team's Cal.com calendar (lib/booking.ts), which loads
// only when the visitor asks for it. Every "See a demo" button comes here.
export default async function DemoPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  return <DemoView legal={legalTitles(locale)} />;
}

const SECTIONS = ["book", "cover", "before"] as const;

function DemoView({ legal }: { legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Demo");
  const contact = useTranslations("Contact");
  const start = useStart();
  return (
    <HelpLayout
      bar={<p className="flex h-full items-center text-sm font-medium">{contact("nav.support")}</p>}
      groups={[
        {
          title: contact("nav.support"),
          links: [
            { label: t("nav"), href: "/demo", current: true },
            { label: contact("nav.contact"), href: "/contact" },
            { label: start.label, href: start.href },
          ],
        },
        {
          title: contact("nav.help"),
          links: [
            { label: contact("nav.docs"), href: "/docs" },
            { label: contact("nav.faq"), href: "/#faq" },
            { label: contact("nav.security"), href: "/security" },
            { label: legal.privacy, href: "/privacy" },
          ],
        },
      ]}
      sections={SECTIONS.map((id) => ({ id, label: t(`toc.${id}`) }))}
      legal={legal}
      after={<Closing />}
    >
      <PageHeading eyebrow={t("eyebrow")} title={t("title")} subtitle={t("subtitle")} />

      <section id="book" aria-label={t("toc.book")} className="scroll-mt-16">
        <CalBooking />
        <div className="mt-4 flex flex-wrap items-center gap-x-3 gap-y-4 rounded-[20px] bg-chrome/60 p-5 ring-1 ring-ink/[0.08]">
          <Mail className="size-5 shrink-0 text-accent" />
          <p className="min-w-[200px] flex-1 text-[15px] leading-[22.5px] text-ink/70">
            {t.rich("strip.text", { strong: (chunks) => <strong className="font-medium text-ink">{chunks}</strong> })}
          </p>
          <Pill size="sm" href={mailTo(contact("cards.demo.title"))} className="h-9">
            {t("strip.button")}
          </Pill>
        </div>
      </section>

      <PageSectionBlock id="cover" title={t("toc.cover")}>
        <p className={`mt-3 ${prose}`}>{t("cover.intro")}</p>
        <ul className={`mt-4 flex list-disc flex-col gap-2 pl-[22px] marker:text-accent ${prose}`}>
          {(["i1", "i2", "i3", "i4"] as const).map((i) => (
            <li key={i} className="pl-1">
              {t(`cover.${i}`)}
            </li>
          ))}
        </ul>
      </PageSectionBlock>

      <PageSectionBlock id="before" title={t("toc.before")}>
        <p className={`mt-3 ${prose}`}>
          {t.rich("before.preview", {
            link: (chunks) => (
              <Link href="/preview" className={textLink}>
                {chunks}
              </Link>
            ),
          })}
        </p>
        <p className={`mt-4 ${prose}`}>
          {t.rich("before.privacy", {
            link: (chunks) => (
              <Link href="/privacy" className={textLink}>
                {chunks}
              </Link>
            ),
          })}
        </p>
      </PageSectionBlock>
    </HelpLayout>
  );
}
