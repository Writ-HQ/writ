"use client";

import { useLocale, useTranslations } from "next-intl";
import { startTransition, useActionState, useEffect, useState } from "react";

import { signInStep } from "@/app/[locale]/login/actions";
import { ProviderLogo } from "@/components/auth/provider-logo";
import { secondaryButton } from "@/components/auth/styles";
import type { SignInProvider, SignInView } from "@/lib/auth/sign-in-steps";

export const PROVIDER_NAMES: Record<SignInProvider, string> = { google: "Google", microsoft: "Microsoft", facebook: "Facebook" };

// Continue with Google, Microsoft or Facebook: those set up in Zitadel
// (decision 0069, phase 5), above the form for an email address. The list
// is kept from when the page opened; a later step's render has none.
export function ProviderButtons({ authRequest, providers }: { authRequest: string; providers: SignInProvider[] }) {
  const t = useTranslations("Auth.signIn");
  const locale = useLocale();
  const [list] = useState(providers);
  const [view, dispatch, pending] = useActionState(signInStep, { step: "email" } satisfies SignInView as SignInView);

  useEffect(() => {
    if (view.callbackUrl) window.location.assign(view.callbackUrl);
  }, [view]);

  if (list.length === 0) return null;
  const choose = (provider: SignInProvider) => {
    const form = new FormData();
    for (const [k, v] of Object.entries({ intent: "provider", authRequest, provider, locale })) form.set(k, v);
    startTransition(() => dispatch(form));
  };
  return (
    <div className="mb-6">
      {view.error && (
        <p role="alert" data-provider-error className="mb-5 rounded-[10px] border border-line bg-panel px-3.5 py-3 text-sm">
          {t(`errors.${view.error}`)}
        </p>
      )}
      <ul className="space-y-3">
        {list.map((provider) => (
          <li key={provider}>
            <button
              type="button"
              data-provider={provider}
              disabled={pending || !!view.callbackUrl}
              onClick={() => choose(provider)}
              className={`${secondaryButton} gap-3 disabled:opacity-60`}
            >
              <ProviderLogo provider={provider} />
              {t("continueWith", { provider: PROVIDER_NAMES[provider] })}
            </button>
          </li>
        ))}
      </ul>
      <p className="mt-6 flex items-center gap-3 text-sm text-muted before:h-px before:flex-1 before:bg-line after:h-px after:flex-1 after:bg-line">
        {t("or")}
      </p>
    </div>
  );
}
