import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { LocaleSwitcher } from "@/components/locale-switcher";
import { Check } from "@/components/ui/icons";
import { addressLines } from "@/lib/public-api";

type Organisation = { name: string; postal_address?: string; email?: string };

type Props = {
  children: ReactNode;
  /** Who is asking, shown under the card. A signup form must say so. */
  organisation?: Organisation;
  /** This page's path without the locale, for the language links. Left out
   * on pages whose language comes from the link itself. */
  localeHref?: string;
  /** Inside another website's frame: no full-height page, no language links. */
  embed?: boolean;
};

// The frame of the pages a tenant's visitors see: a signup form, a
// confirmation link and an unsubscribe link. They belong to the tenant,
// not to Writ, so there is no Writ navigation: one card, who is asking,
// and a quiet line naming Writ.
export function PublicPage({ children, organisation, localeHref, embed = false }: Props) {
  const t = useTranslations("PublicPage");
  return (
    <div className={embed ? "text-ink" : "min-h-dvh bg-[#fbfbfa] text-ink"}>
      <div className={embed ? "mx-auto flex w-full max-w-[560px] flex-col p-1" : "mx-auto flex min-h-dvh w-full max-w-[520px] flex-col px-5 py-6"}>
        {!embed && <div className="flex h-5 justify-end">{localeHref && <LocaleSwitcher compact href={localeHref} />}</div>}
        <main className={embed ? "flex flex-col" : "flex flex-1 flex-col justify-center py-10"}>
          <div className="overflow-hidden rounded-[18px] bg-white p-7 ring-1 ring-line sm:p-9">{children}</div>
          {organisation && (
            <address className="mt-6 px-2 text-[13px] leading-5 not-italic text-muted">
              <span className="font-medium text-ink">{organisation.name}</span>
              {organisation.postal_address &&
                addressLines(organisation.postal_address).map((line) => (
                  <span key={line} className="block">
                    {line}
                  </span>
                ))}
              {organisation.email && (
                <a href={`mailto:${organisation.email}`} className="block underline-offset-4 hover:underline">
                  {organisation.email}
                </a>
              )}
            </address>
          )}
        </main>
        <p className={`text-center text-[12px] text-faint ${embed ? "mt-3" : ""}`}>{t("madeWith")}</p>
      </div>
    </div>
  );
}

/** A card's whole content when there is only something to say. */
export function Notice({ title, body, done = false }: { title: string; body: string; done?: boolean }) {
  return (
    <div role="status">
      {done && (
        <span className="mb-4 flex size-9 items-center justify-center rounded-full bg-ink text-white">
          <Check className="size-4" strokeWidth={2.25} />
        </span>
      )}
      <h1 className="text-[24px] leading-[30px] font-medium tracking-[-0.02em]">{title}</h1>
      <p className="mt-2 text-[15px] leading-[22px] text-muted">{body}</p>
    </div>
  );
}

export const buttonStyle =
  "press flex h-11 w-full items-center justify-center rounded-full bg-ink text-[15px] font-medium text-white transition-colors hover:bg-ink-soft/85 disabled:opacity-60";
