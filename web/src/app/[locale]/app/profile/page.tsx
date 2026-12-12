import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { SignOutButton } from "@/components/auth/sign-out-dialog";
import { accountFrom } from "@/components/dashboard/account";
import { AccountAvatar } from "@/components/dashboard/account-avatar";
import { AvatarPicker } from "@/components/settings/avatar-picker";
import { PageTitle } from "@/components/dashboard/kit";
import { LocaleSwitcher } from "@/components/locale-switcher";
import { EmailChange, LeaveWorkspace, NameForm } from "@/components/settings/profile-editor";
import { SettingsCard } from "@/components/settings/settings-card";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { apiFor, getMe } from "@/lib/api/server";
import { ownSignInConfigured } from "@/lib/auth/own-sign-in";
import { redirectForProblem } from "@/lib/auth/server";
import { workspaceContext } from "@/lib/workspace/server";

import { changeMyEmail, chooseAvatar, leaveWorkspaceFromProfile, renameMe } from "./actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.profile");
  return { title: `${t("title")} — Writ` };
}

// The signed-in person's own page (decision 0071): their name and address,
// changed here (Zitadel keeps both; the API changes them there), how they
// sign in, the language Writ is shown in, their workspaces, and signing
// out. Without Writ's own sign-in on this server, the name and address are
// shown and not changed.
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
  const api = apiFor(session);
  const own = ownSignInConfigured() && api;
  const [profile, methods] = own
    ? await Promise.all([callApi(() => api.GET("/v1/me/profile")), callApi(() => api.GET("/v1/me/sign-in-methods"))])
    : [null, null];
  const editable = profile?.ok ? { givenName: profile.data.given_name, familyName: profile.data.family_name, email: profile.data.email } : null;

  return (
    <div>
      <PageTitle title={t("title")} description={t("description")} />

      <section aria-labelledby="who-heading" className="mt-8">
        <SettingsCard headingId="who-heading" title={t("accountTitle")} body={t("accountBody")}>
          <div className="flex items-start gap-4">
            {api ? <AvatarPicker account={account} choose={chooseAvatar} /> : <AccountAvatar account={account} className="size-14" />}
            <div className="min-w-0 flex-1">
              {editable ? (
                <NameForm profile={editable} rename={renameMe} />
              ) : (
                <p className="truncate pt-3 text-[14px] font-medium">{account.name || <span className="text-muted">{t("noName")}</span>}</p>
              )}
            </div>
          </div>
        </SettingsCard>
      </section>

      <section aria-labelledby="email-heading" className="mt-8">
        <SettingsCard headingId="email-heading" title={t("emailTitle")} body={t("emailBody")}>
          {editable ? (
            <EmailChange email={editable.email} change={changeMyEmail} />
          ) : (
            <p className="text-[13.5px] font-medium">{account.email || <span className="text-muted">{t("noEmail")}</span>}</p>
          )}
        </SettingsCard>
      </section>

      <section aria-labelledby="security-heading" className="mt-8">
        <SettingsCard headingId="security-heading" title={t("securityTitle")} body={t("securityBody")}>
          {methods?.ok && (
            <ul className="mb-4 flex flex-wrap gap-2 text-[12.5px]" data-sign-in-summary>
              <li className="rounded-full bg-panel px-2.5 py-1 ring-1 ring-line">{t("methodsPasskeys", { count: methods.data.passkeys.length })}</li>
              <li className="rounded-full bg-panel px-2.5 py-1 ring-1 ring-line">{t("methodsApp", { on: String(methods.data.authenticator_app) })}</li>
              <li className="rounded-full bg-panel px-2.5 py-1 ring-1 ring-line">{t("methodsKeys", { count: methods.data.security_keys.length })}</li>
            </ul>
          )}
          {own && (
            <Link href="/app/settings/sign-in" className={buttonStyles({ size: "sm" })}>
              {t("manageSignIn")}
            </Link>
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
                <span className="flex items-center gap-2">
                  {w.id === current?.id && <span className="rounded-full bg-panel px-2 py-0.5 text-[12px] text-ink/70 ring-1 ring-line">{t("current")}</span>}
                  <LeaveWorkspace id={w.id} name={w.name} leave={leaveWorkspaceFromProfile} />
                </span>
              </li>
            ))}
          </ul>
        </SettingsCard>
      </section>

      <section aria-labelledby="sign-out-heading" className="mt-8">
        <SettingsCard headingId="sign-out-heading" title={t("signOutTitle")} body={t("signOutBody")}>
          <SignOutButton locale={locale} className={buttonStyles({ size: "sm" })}>
            {t("signOut")}
          </SignOutButton>
        </SettingsCard>
      </section>
    </div>
  );
}
