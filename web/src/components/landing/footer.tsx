import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { AbuseLink } from "@/components/abuse-contact";
import { CookieSettingsButton } from "@/components/cookie-consent";
import { LocaleSwitcher } from "@/components/locale-switcher";
import { MapleLeafRed } from "@/components/ui/icons";
import { Logo } from "@/components/ui/logo";
import { Pill } from "@/components/ui/pill";
import { Link } from "@/i18n/navigation";

import { Container } from "./container";
import { useStart } from "./start";

// Measurements from the reference footer at 1470px wide: 46px of top
// padding; the logo top-left and the copyright bottom-left; five 153px
// link columns starting 417px in, 32px apart; notes 56px below them in two
// columns; then a closing line in large type.

type FooterLink = { label: string; href?: string; node?: ReactNode };

const linkClass = "inline-block text-left text-base leading-[21px] font-medium text-white hover:text-white/70";

function LinkColumn({ title, links, children }: { title: string; links: FooterLink[]; children?: ReactNode }) {
  return (
    <div className="flex flex-col gap-4">
      <h2 className="text-base leading-[21px] font-normal text-white/60">{title}</h2>
      <ul className="flex flex-col gap-2 border-l border-white pl-4">
        {links.map(({ label, href, node }) => (
          <li key={label}>
            {node ?? (href ? (
              <Link href={href} className="inline-block text-base leading-[21px] font-medium text-white hover:text-white/70">
                {label}
              </Link>
            ) : (
              <button type="button" className="inline-block text-left text-base leading-[21px] font-medium text-white hover:text-white/70">
                {label}
              </button>
            ))}
          </li>
        ))}
      </ul>
      {children && <div className="flex">{children}</div>}
    </div>
  );
}

export function Footer() {
  const t = useTranslations("Landing");
  const f = useTranslations("Landing.footer");
  const start = useStart();
  const year = new Date().getFullYear();
  const notes = ["n1", "n2", "n3", "n4", "n5", "n6", "n7", "n8", "n9", "n10"] as const;

  return (
    <footer className="overflow-hidden bg-ink pt-[46px] text-white">
      <Container>
        <div className="grid gap-12 lg:grid-cols-[385px_1fr] lg:gap-8">
          {/* Logo at the top, copyright at the bottom. */}
          <div className="flex flex-col justify-between gap-10 lg:py-8 max-lg:order-last">
            <Logo className="max-lg:hidden" />
            <div className="space-y-1">
              <p className="text-xs leading-4 font-medium">{f("copyright", { year })}</p>
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs leading-4 font-medium text-faint">
                <Link href="/terms" className="underline underline-offset-2 hover:text-white">
                  {f("terms")}
                </Link>
                <Link href="/privacy" className="underline underline-offset-2 hover:text-white">
                  {f("privacy")}
                </Link>
                <AbuseLink className="underline underline-offset-2 hover:text-white" />
                <span aria-hidden="true">·</span>
                <LocaleSwitcher inverse className="text-xs" />
              </div>
            </div>
          </div>

          <div>
            <Logo className="lg:hidden" />
            <nav aria-label={f("sitemap")} className="grid grid-cols-2 gap-8 max-lg:mt-10 sm:grid-cols-3 xl:grid-cols-5 lg:py-8">
              <LinkColumn
                title={t("nav.useCases")}
                links={(["offices", "campaigns", "advocacy", "charities", "businesses"] as const).map((key) => ({
                  label: t(`builtFor.${key}.title`),
                  href: `/use-cases/${key}`,
                }))}
              />
              <LinkColumn
                title={f("policies")}
                links={[
                  { label: f("terms"), href: "/terms" },
                  { label: f("acceptableUse"), href: "/acceptable-use" },
                  { label: f("privacyPolicy"), href: "/privacy" },
                  { label: f("cookies"), href: "/cookies" },
                  { label: "cookie-settings", node: <CookieSettingsButton className={linkClass} /> },
                  { label: f("subprocessors"), href: "/subprocessors" },
                  { label: f("dataDeletion"), href: "/data-deletion" },
                ]}
              />
              <LinkColumn
                title={f("company")}
                links={[
                  { label: f("manifesto"), href: "/manifesto" },
                  { label: t("nav.blog"), href: "/blog" },
                  { label: f("contact"), href: "/contact" },
                ]}
              >
                <Pill variant="outline-inverse" size="sm" href="/demo">
                  {t("nav.demo")}
                </Pill>
              </LinkColumn>
              <LinkColumn
                title={f("resources")}
                links={[
                  { label: f("docs"), href: "/docs" },
                  { label: f("changelog"), href: "/changelog" },
                  { label: f("brand"), href: "/brand" },
                  { label: f("security"), href: "/security" },
                  { label: f("accessibility"), href: "/accessibility" },
                ]}
              />
              <div className="flex flex-col gap-4">
                <h2 className="text-sm leading-[18px] font-medium text-white/60">{f("getStarted")}</h2>
                <div className="flex flex-col items-start gap-2">
                  <Pill variant="solid-inverse" size="sm" href={start.href}>
                    {start.label}
                  </Pill>
                  <Pill variant="outline-inverse" size="sm" href="/login">
                    {t("nav.login")}
                  </Pill>
                </div>
              </div>
            </nav>

            <section aria-labelledby="footer-notes" className="mt-14">
              <h2 id="footer-notes" className="text-sm leading-[18px] font-medium text-white/60">
                {f("notesTitle")}
              </h2>
              {/* Two columns of five, numbered down each column. The number
                  sits in a fixed-width column so every note's text lines up,
                  including after "10.". */}
              <div className="mt-4 grid gap-[10px] sm:grid-cols-2 sm:gap-8">
                {[notes.slice(0, 5), notes.slice(5)].map((group, g) => (
                  <ol key={g} start={g * 5 + 1} className="flex flex-col gap-[10px]">
                    {group.map((n, i) => (
                      <li key={n} className="grid grid-cols-[1.375rem_1fr] text-xs leading-4 text-faint">
                        <span className="tabular-nums">{g * 5 + i + 1}.</span>
                        <span>
                          {n === "n10"
                            ? f.rich("n10", {
                                terms: (chunks) => <NoteLink href="/terms">{chunks}</NoteLink>,
                                privacy: (chunks) => <NoteLink href="/privacy">{chunks}</NoteLink>,
                              })
                            : f(n)}
                        </span>
                      </li>
                    ))}
                  </ol>
                ))}
              </div>
            </section>
          </div>
        </div>
      </Container>

      {/* A closing line, large, across the foot of the page, and a maple leaf. */}
      <Container className="flex items-center justify-between gap-6 pt-10 pb-14 sm:gap-10 lg:pt-14 lg:pb-20">
        <p className="text-[44px] leading-[0.95] font-medium tracking-[-0.045em] text-balance text-white sm:text-[64px] lg:text-[96px]">
          {f("closingLine")}
        </p>
        <MapleLeafRed className="w-16 shrink-0 sm:w-28 lg:w-44" />
      </Container>
    </footer>
  );
}

// A link inside a note: white and underlined, as in the reference.
function NoteLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link href={href} className="text-white underline decoration-white/40 underline-offset-2 hover:decoration-white">
      {children}
    </Link>
  );
}

