import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { SignOutForm } from "@/components/auth/sign-out-form";
import { accountFrom } from "@/components/dashboard/account";
import { PageTitle } from "@/components/dashboard/kit";
import { LocaleSwitcher } from "@/components/locale-switcher";
import { SettingsCard } from "@/components/settings/settings-card";
import { routing } from "@/i18n/routing";
import { getMe } from "@/lib/api/server";
import { accountPageUrl } from "@/lib/auth/account-page";
import { readAuthConfig } from "@/lib/auth/config";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.profile");
  return { title: `${t("title")} — Writ` };
}

// The signed-in person's own page: who they are signed in as, the
// language Writ is shown in, the workspaces they belong to and their role
// in each, and signing out. Name, email, password and two-step
// verification belong to their sign-in account (Zitadel), so this page
// shows them and links there rather than changing them.
export default async function ProfilePage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const { session, workspaces, current } = await workspaceContext(locale);
  const t = await getTranslations("App.profile");
  const tr = await getTranslations("App.roles");
  const tk = await getTranslations("App.kinds");

  const me = await getMe(session);
  if (!me.ok) redirectForProblem(me.problem, session, locale);
  const account = accountFrom(me.data);
  const auth = readAuthConfig();
  const manage = auth.ok ? accountPageUrl(auth.config.issuer) : null;

  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />

      <section aria-labelledby="who-heading" className="mt-8">
        <SettingsCard headingId="who-heading" title={t("accountTitle")} body={t("accountBody")}>
          <div className="flex items-center gap-4">
            <span className="flex size-12 shrink-0 items-center justify-center rounded-full bg-accent-bright text-[16px] font-medium text-ink">{account.initials}</span>
            <dl className="grid min-w-0 gap-x-8 gap-y-2 text-[13.5px] sm:grid-cols-[auto_1fr]">
              <dt className="text-muted">{t("name")}</dt>
              <dd className="truncate">{account.name || <span className="text-muted">{t("noName")}</span>}</dd>
              <dt className="text-muted">{t("email")}</dt>
              <dd className="truncate">{account.email || <span className="text-muted">{t("noEmail")}</span>}</dd>
            </dl>
          </div>
          {manage && (
            <a href={manage} target="_blank" rel="noopener noreferrer" className={`${buttonStyles({ size: "sm" })} mt-5`}>
              {t("manage")}
            </a>
          )}
        </SettingsCard>
      </section>

      <section aria-labelledby="security-heading" className="mt-8">
        <SettingsCard headingId="security-heading" title={t("securityTitle")} body={t("securityBody")}>
          {manage && (
            <a href={manage} target="_blank" rel="noopener noreferrer" className={buttonStyles({ size: "sm" })}>
              {t("manageSecurity")}
            </a>
          )}
        </SettingsCard>
      </section>

      <section aria-labelledby="language-heading" className="mt-8">
        <SettingsCard headingId="language-heading" title={t("languageTitle")} body={t("languageBody")}>
          <LocaleSwitcher href="/app/profile" className="text-[14px]" />
        </SettingsCard>
      </section>

      <section aria-labelledby="workspaces-heading" className="mt-8">
        <SettingsCard headingId="workspaces-heading" title={t("workspacesTitle")} body={t("workspacesBody")}>
          <ul className="flex flex-col divide-y divide-line rounded-xl ring-1 ring-line">
            {workspaces.map((w) => (
              <li key={w.id} className="flex flex-wrap items-center justify-between gap-3 px-3 py-2.5 text-[13.5px]">
                <span className="min-w-0">
                  <span className="block truncate font-medium">{w.name}</span>
                  <span className="block text-[12.5px] text-muted">
                    {tr(w.role)} · {tk(w.kind)}
                  </span>
                </span>
                {w.id === current?.id && <span className="rounded-full bg-panel px-2 py-0.5 text-[12px] text-ink/70 ring-1 ring-line">{t("current")}</span>}
              </li>
            ))}
          </ul>
        </SettingsCard>
      </section>

      <section aria-labelledby="sign-out-heading" className="mt-8">
        <SettingsCard headingId="sign-out-heading" title={t("signOutTitle")} body={t("signOutBody")}>
          <SignOutForm locale={locale} className={buttonStyles({ size: "sm" })}>
            {t("signOut")}
          </SignOutForm>
        </SettingsCard>
      </section>
    </div>
  );
}
