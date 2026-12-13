import { useTranslations } from "next-intl";
import type { ComponentType, SVGProps } from "react";

import { Container } from "@/components/landing/container";
import { Footer } from "@/components/landing/footer";
import { Navbar } from "@/components/landing/header";
import { ChatSolid, LayersSolid, LedgerSolid, LifebuoySolid } from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";
import { Link } from "@/i18n/navigation";

import { AskedFor } from "./asked-for";

type IconType = ComponentType<SVGProps<SVGSVGElement>>;

// Places a lost visitor most often meant to go.
const PLACES = [
  { key: "features", href: "/features", icon: LayersSolid },
  { key: "docs", href: "/docs", icon: LedgerSolid },
  { key: "faq", href: "/#faq", icon: ChatSolid },
  { key: "contact", href: "/contact", icon: LifebuoySolid },
] as const satisfies readonly { key: string; href: string; icon: IconType }[];

/**
 * The public website's 404: the site header, a pale sky with "404" in the
 * wordmark's serif, the address that was asked for, the way home, a few
 * places the visitor may have meant, and the footer.
 */
export function NotFoundPage() {
  const t = useTranslations("NotFound");
  return (
    <>
      <title>{`${t("metaTitle")} — Writ`}</title>
      <Navbar />
      <main>
        <Container className="pt-6 pb-20 sm:pt-10">
          <section className="relative overflow-hidden rounded-[28px] bg-sky px-6 py-16 text-center sm:px-12 sm:py-24">
            <p aria-hidden="true" className="font-serif text-[clamp(120px,22vw,260px)] leading-[0.8] tracking-[-0.04em] text-white/80 select-none [text-shadow:0_8px_40px_rgb(0_40_80/0.18)]">
              404
            </p>
            <p className="mt-8 text-sm font-medium text-ink/60">{t("eyebrow")}</p>
            <h1 className="mx-auto mt-2 max-w-xl text-[clamp(30px,4.4vw,48px)] leading-[1.08] font-medium tracking-[-0.035em] text-ink">{t("title")}</h1>
            <p className="mx-auto mt-4 max-w-lg text-base leading-7 text-ink/70 sm:text-lg">{t("body")}</p>
            <AskedFor />
            <div className="mt-8 flex flex-wrap items-center justify-center gap-3">
              <Pill size="lg" href="/">
                {t("home")}
              </Pill>
              <Pill size="lg" variant="outline-light" href="/contact" className="bg-white/40">
                {t("report")}
              </Pill>
            </div>
          </section>

          <section aria-labelledby="not-found-places" className="mt-14">
            <h2 id="not-found-places" className="text-xl font-medium tracking-[-0.02em]">
              {t("places.title")}
            </h2>
            <ul className="mt-5 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              {PLACES.map(({ key, href, icon: Icon }) => (
                <li key={key}>
                  <Link
                    href={href}
                    className="group flex h-full flex-col gap-3 rounded-[20px] bg-white p-5 ring-1 ring-ink/[0.08] transition-shadow hover:shadow-[0_8px_24px_-12px_rgb(0_0_0/0.16)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
                  >
                    <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
                      <Icon className="size-5" />
                    </span>
                    <span className="text-base leading-6 font-medium tracking-[-0.015em]">{t(`places.${key}.title`)}</span>
                    <span className="text-sm leading-[21.7px] text-ink/60">{t(`places.${key}.body`)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        </Container>
      </main>
      <Footer />
    </>
  );
}
