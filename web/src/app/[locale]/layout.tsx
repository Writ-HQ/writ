import type { Metadata } from "next";
import { Instrument_Serif } from "next/font/google";
import { hasLocale, NextIntlClientProvider } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import type { ReactNode } from "react";

import { CookieConsent } from "@/components/cookie-consent";
import { SmoothScroll } from "@/components/smooth-scroll";
import { routing } from "@/i18n/routing";

// Host Grotesk for headings and body, as on the tokensupply site: the
// variable font from Fontsource ships with the app and is served from this
// site. Set as --font-sans in globals.css.
import "@fontsource-variable/host-grotesk";

import "../globals.css";

// The wordmark's typeface. One weight only (400).
const instrumentSerif = Instrument_Serif({
  weight: "400",
  subsets: ["latin", "latin-ext"],
  variable: "--font-instrument-serif",
  display: "swap",
});

type Props = {
  children: ReactNode;
  params: Promise<{ locale: string }>;
};

// Build both languages ahead of time.
export function generateStaticParams() {
  return routing.locales.map((locale) => ({ locale }));
}

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("Metadata");
  return {
    title: t("title"),
    description: t("description"),
    alternates: {
      languages: Object.fromEntries(routing.locales.map((locale) => [locale, `/${locale}`])),
    },
  };
}

// The root layout. It lives under [locale] so that <html lang> is right
// for each language.
export default async function LocaleLayout({ children, params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) {
    notFound();
  }

  // data-scroll-behavior: the page scrolls smoothly to its own anchors,
  // but Next.js turns that off while changing page, so a new page starts
  // at its top instead of gliding there from where you were.
  return (
    <html lang={locale} className={instrumentSerif.variable} data-scroll-behavior="smooth">
      <body className="min-h-dvh font-sans antialiased">
        <SmoothScroll />
        <NextIntlClientProvider>
          {children}
          <CookieConsent />
        </NextIntlClientProvider>
      </body>
    </html>
  );
}
