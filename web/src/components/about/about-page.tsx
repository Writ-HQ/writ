import { useTranslations } from "next-intl";

import { Logo } from "@/components/ui/logo";
import { Link } from "@/i18n/navigation";

import { Landscape } from "./landscape";

// The about page, dark: one narrow column with the logo, a statement, a
// landscape at dusk, a few short paragraphs, what Writ holds to, and a
// sign-off. Paragraph keys are listed here so both languages keep the same
// shape.
const PARAGRAPHS = ["p1", "p2", "p3", "p4", "p5", "p6"] as const;
const PRINCIPLES = ["yours", "apart", "canada", "everyone"] as const;

export function AboutPage() {
  const t = useTranslations("About");
  return (
    <div className="min-h-dvh bg-[#0a0a0a] text-white">
      <div className="mx-auto max-w-[700px] px-6 pt-14 pb-24 sm:pt-20 md:pb-32">
        <Link href="/" aria-label={t("home")} className="block w-fit text-white transition-opacity hover:opacity-70">
          <Logo />
        </Link>

        <main>
          <h1 className="mt-24 text-[24px] leading-[1.4] font-medium tracking-[-0.01em] text-balance sm:text-[28px]">{t("statement")}</h1>

          <div className="mt-14 overflow-hidden rounded-[16px]">
            <Landscape />
          </div>

          <div className="mt-14 space-y-6 text-[17px] leading-[29px] text-white/70 sm:text-[18px] sm:leading-[30px]">
            {PARAGRAPHS.map((key) => (
              <p key={key} className="text-pretty">
                {t(key)}
              </p>
            ))}
          </div>

          <section className="mt-14 space-y-5 text-[17px] leading-[29px] sm:text-[18px] sm:leading-[30px]">
            <h2 className="font-medium text-white">{t("principles.title")}</h2>
            <ul className="space-y-4 text-white/70">
              {PRINCIPLES.map((key) => (
                <li key={key} className="flex gap-3">
                  <span aria-hidden="true" className="text-white/35">
                    –
                  </span>
                  <span className="text-pretty">
                    <span className="text-white">{t(`principles.${key}.title`)}</span> {t(`principles.${key}.desc`)}
                  </span>
                </li>
              ))}
            </ul>
          </section>
        </main>

        <footer className="mt-16 border-t border-white/10 pt-8 text-[16px] leading-[27px] text-white/70 md:mt-20 md:text-[18px] md:leading-[30px]">
          <p>{t("signoff")}</p>
          <p className="text-white">{t("team")}</p>
          <p className="mt-6">
            <Link href="/manifesto" className="text-white underline decoration-white/30 underline-offset-4 transition-colors hover:decoration-white">
              {t("manifesto")}
            </Link>
            {" · "}
            <Link href="/contact" className="text-white underline decoration-white/30 underline-offset-4 transition-colors hover:decoration-white">
              {t("contact")}
            </Link>
          </p>
        </footer>
      </div>
    </div>
  );
}
