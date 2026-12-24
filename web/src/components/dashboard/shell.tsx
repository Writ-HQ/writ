"use client";

import { useLocale, useTranslations } from "next-intl";
import { createContext, Fragment, useContext, useEffect, useRef, useState, useTransition, type ReactNode } from "react";
import { toast } from "sonner";

import { SignOutDialog } from "@/components/auth/sign-out-dialog";
import { WritMark } from "@/components/ui/logo";
import { Link, usePathname } from "@/i18n/navigation";
import { errorText } from "@/lib/actions/errors";
import type { ActionResult } from "@/lib/actions/result";
import type { Role } from "@/lib/workspace/roles";
import type { ChosenSection, Pack } from "@/lib/workspace/workspace";

import type { Account } from "./account";
import { AccountAvatar } from "./account-avatar";
import { offices, previewCounts } from "./data";
import { Glyph } from "./kit";
import { ADMIN_TABS, activeAdminTab, inAdminPanel } from "@/lib/admin/admin";

import { visibleSections, type SectionKey } from "./sections";
import { useRubberBand } from "./rubber-band";
import { tourSteps } from "@/lib/tour/steps";
import { can } from "@/lib/workspace/roles";
import { WelcomeTour } from "./welcome-tour";
import { useStored } from "./use-stored";


function Wordmark({ hideWhenSlim = false }: { hideWhenSlim?: boolean }) {
  return (
    <span className="flex items-center gap-2 px-1">
      <WritMark withDot className="h-[17px] w-auto shrink-0" />
      <span className={`font-serif text-[25px] leading-5 font-normal tracking-[-0.01em] ${hideWhenSlim ? "lg:hidden" : ""}`}>Writ</span>
    </span>
  );
}

const AccountContext = createContext<Account | null>(null);

/** The account the shell was given, for pages inside it (the greeting). */
export function useAccount(): Account {
  const account = useContext(AccountContext);
  if (!account) throw new Error("useAccount outside DashboardShell");
  return account;
}

/** The account row at the foot of the sidebar, with its own small menu. */
function AccountRow({ slim, account, signOut }: { slim: boolean; account: Account; signOut: boolean }) {
  const t = useTranslations("Dashboard.shell");
  const locale = useLocale();
  // The name, or the email address when the provider gave no name.
  const label = account.name || account.email;
  const [open, setOpen] = useState(false);
  // Outside the menu, which closes when the dialog is clicked.
  const [leaving, setLeaving] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div ref={ref} className="relative mt-1 border-t border-white/10 pt-2">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        aria-haspopup="menu"
        title={slim ? label : undefined}
        className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-white/[0.07] ${slim ? "lg:justify-center lg:px-0" : ""}`}
      >
        <AccountAvatar account={account} />
        <span className={`min-w-0 flex-1 ${slim ? "lg:hidden" : ""}`}>
          <span className="block truncate text-[15px] font-medium">{label}</span>
          {account.name && account.email && <span className="block truncate text-[13.5px] text-white/50">{account.email}</span>}
        </span>
        <Glyph className={`size-3.5 shrink-0 text-white/40 ${slim ? "lg:hidden" : ""}`} d="M5 10l3 3 3-3M5 6l3-3 3 3" />
      </button>

      {open && (
        <div
          role="menu"
          className="absolute bottom-full left-0 z-50 mb-1 w-full min-w-[200px] overflow-hidden rounded-xl border border-line bg-white py-1 shadow-[0_12px_32px_-12px_rgb(15_23_42/0.25)]"
        >
          <Link href="/app/profile" role="menuitem" onClick={() => setOpen(false)} className="block px-3 py-2 text-[15px] text-ink/75 hover:bg-panel hover:text-ink">
            {t("profile")}
          </Link>
          {signOut && (
            <div className="border-t border-line/70">
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  setOpen(false);
                  setLeaving(true);
                }}
                className="block w-full px-3 py-2 text-left text-[15px] text-ink/75 hover:bg-panel hover:text-ink"
              >
                {t("signOut")}
              </button>
            </div>
          )}
        </div>
      )}
      {signOut && <SignOutDialog open={leaving} onOpenChange={setLeaving} locale={locale} />}
    </div>
  );
}

/**
 * The signed-in shell: a sidebar with the sections in groups and the
 * account; a top bar with the office switcher. Below lg the sidebar is a
 * drawer opened from a menu button. On large screens it can shrink to its
 * icons, remembered per viewer.
 */
export function DashboardShell({
  children,
  banner,
  account,
  signOut = false,
  workspace,
  switchWorkspace,
  counts,
  current,
  tour,
}: {
  children: ReactNode;
  /** Above every page of the workspace, such as the trial's; not in the admin panel, which belongs to no workspace. */
  banner?: ReactNode;
  /** The signed-in user's, or a fictional one in the preview. */
  account: Account;
  /** Offer to sign out: in the app, not in the preview. */
  signOut?: boolean;
  /**
   * The user's workspaces, the current one and their role in it. Left out
   * in the preview, which shows fictional offices and every section.
   */
  workspace?: ShellWorkspace;
  /** The server action that switches workspace. */
  switchWorkspace?: (locale: string, id: string) => Promise<ActionResult>;
  /** Badges beside sections (the preview's are fictional). */
  counts?: Partial<Record<SectionKey, number>>;
  /** The section to mark as open, for the preview, whose paths are not the app's. */
  current?: SectionKey;
  /**
   * The welcome tour, in a workspace that can be used: shown at once to
   * someone who has not seen it, and from the account menu to anyone.
   * markSeen records it (once) when they finish or skip it.
   */
  tour?: { seen: boolean; markSeen: (locale: string) => Promise<ActionResult> };
}) {
  const t = useTranslations("Dashboard");
  const ta = useTranslations("App.admin");
  const pathname = usePathname();
  // In the admin panel the sidebar lists its sections, not a workspace's.
  const admin = Boolean(workspace?.admin) && inAdminPanel(pathname);
  const adminTab = activeAdminTab(pathname);
  const [drawer, setDrawer] = useState(false);
  const shown = (workspace ? visibleSections(workspace.role, workspace.packs, workspace.sections ?? null) : visibleSections(undefined)).filter(
    (s) => s.key !== "ask" || workspace?.asks,
  );
  const badges: Partial<Record<SectionKey, number>> = counts ?? (workspace ? {} : previewCounts);
  const [sidebar, setSidebar] = useStored("writ-sidebar");
  const slim = sidebar === "slim";
  const toggleSlim = () => setSidebar(slim ? "wide" : "slim");
  // The sidebar's list of links scrolls by itself and bounces at its ends;
  // the page does not.
  const [sideList, setSideList] = useState<HTMLDivElement | null>(null);
  useRubberBand(sideList);
  const listed = shown.filter((s) => s.key !== "settings");
  const settings = shown.find((s) => s.key === "settings");

  // The tour: in a workspace, outside the admin panel. Open at once for
  // someone who has not seen it; closing it records it, the first time.
  const locale = useLocale();
  const touring = Boolean(tour && workspace?.current && !admin);
  const steps = workspace ? tourSteps(shown.map((s) => s.key), workspace.role !== null && can(workspace.role, "member.manage")) : [];
  const [seen, setSeen] = useState(tour?.seen ?? true);
  const [tourOpen, setTourOpen] = useState(touring && !seen);
  const closeTour = () => {
    setTourOpen(false);
    if (!seen && tour) {
      setSeen(true);
      void tour.markSeen(locale);
    }
  };
  const workspaceName = workspace?.list.find((w) => w.id === workspace.current)?.name ?? "";

  // Close the drawer on navigation, on Escape, and if the window grows
  // past lg; lock the page behind it while it is open.
  const [drawerPath, setDrawerPath] = useState(pathname);
  if (drawerPath !== pathname) {
    setDrawerPath(pathname);
    setDrawer(false);
  }
  useEffect(() => {
    if (!drawer) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setDrawer(false);
    const wide = window.matchMedia("(min-width: 1024px)");
    const onWide = () => wide.matches && setDrawer(false);
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    document.addEventListener("keydown", onKey);
    wide.addEventListener("change", onWide);
    return () => {
      document.body.style.overflow = previous;
      document.removeEventListener("keydown", onKey);
      wide.removeEventListener("change", onWide);
    };
  }, [drawer]);

  const sectionLink = (s: (typeof shown)[number]) => {
    const on = current ? s.key === current : s.href === "/app" ? pathname === "/app" : pathname.startsWith(s.href);
    const label = t(`nav.${s.key}`);
    return (
      <Link
        href={s.href}
        aria-current={on ? "page" : undefined}
        title={slim ? label : undefined}
        data-tour-section={s.key}
        className={`press relative flex shrink-0 items-center gap-2.5 rounded-lg px-2.5 py-[7px] text-[15px] whitespace-nowrap transition-colors data-[tour-on]:z-[60] data-[tour-on]:bg-white/[0.16] data-[tour-on]:text-white data-[tour-on]:ring-2 data-[tour-on]:ring-accent-bright ${
          slim ? "lg:justify-center lg:px-0 lg:py-2" : ""
        } ${
          on ? "bg-white/[0.12] font-medium text-white ring-1 ring-white/15" : "text-white/65 hover:bg-white/[0.07] hover:text-white"
        }`}
      >
        <span className={on ? "text-white" : "text-white/45"}>
          <Glyph d={s.d} vb={"vb" in s ? s.vb : 16} />
        </span>
        <span className={slim ? "lg:sr-only" : ""}>{label}</span>
        {badges[s.key] !== undefined && (
          <span
            className={`ml-auto rounded-full bg-white/[0.12] px-1.5 text-[12.5px] font-medium text-white/80 ${
              slim ? "lg:absolute lg:top-0.5 lg:right-1 lg:ml-0 lg:bg-accent-bright lg:px-1 lg:text-[11px] lg:leading-[14px] lg:text-ink" : ""
            }`}
          >
            {(badges[s.key] ?? 0) > 99 ? "99+" : badges[s.key]}
          </span>
        )}
      </Link>
    );
  };
  // The sidebar's list: it scrolls by itself, inside a frame that clips it
  // while it bounces; it can always scroll a pixel, so the wheel there
  // never reaches the page (overscroll-behavior), even when the list fits.
  const sideClip = "-mx-1 flex flex-1 flex-col lg:min-h-0 lg:overflow-clip";
  const sideScroll = "flex-1 px-1 lg:min-h-0 lg:overflow-y-auto lg:overscroll-contain lg:[scrollbar-color:rgb(255_255_255/0.2)_transparent] lg:[scrollbar-width:thin]";
  const sideItems = "flex flex-col gap-0.5 py-0.5 lg:min-h-[calc(100%+1px)]";

  return (
    <AccountContext.Provider value={account}>
    <div className="flex min-h-dvh flex-col bg-white lg:flex-row">
      <button
        type="button"
        aria-label={t("shell.closeMenu")}
        tabIndex={drawer ? 0 : -1}
        onClick={() => setDrawer(false)}
        className={`fixed inset-0 z-40 bg-ink/50 transition-opacity duration-200 lg:hidden ${drawer ? "opacity-100" : "pointer-events-none opacity-0"}`}
      />
      <aside
        id="dashboard-drawer"
        className={`fixed inset-y-0 left-0 z-50 w-[280px] max-w-[85vw] bg-[#0a0a0a] text-white transition-transform duration-200 ease-out lg:sticky lg:top-0 lg:z-auto lg:h-dvh lg:max-w-none lg:shrink-0 lg:translate-x-0 lg:transition-[width] ${
          drawer ? "translate-x-0" : "-translate-x-full"
        } ${slim ? "lg:w-[68px]" : "lg:w-[220px]"}`}
      >
        <div className={`flex h-full flex-col overflow-y-auto px-4 pt-5 pb-5 lg:overflow-visible ${slim ? "lg:px-3" : ""}`}>
          <div className={`flex items-center justify-between gap-2 ${slim ? "lg:flex-col lg:gap-3" : ""}`}>
            <Link href="/app" aria-label={t("shell.home")}>
              <Wordmark hideWhenSlim={slim} />
            </Link>
            <button
              type="button"
              onClick={() => setDrawer(false)}
              aria-label={t("shell.closeMenu")}
              className="flex size-8 items-center justify-center rounded-lg text-white/55 transition-colors hover:bg-white/[0.07] hover:text-white lg:hidden"
            >
              <Glyph d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
            </button>
            <button
              type="button"
              onClick={toggleSlim}
              aria-label={slim ? t("shell.expand") : t("shell.collapse")}
              aria-expanded={!slim}
              title={slim ? t("shell.expand") : t("shell.collapse")}
              className="hidden size-8 items-center justify-center rounded-lg text-white/45 transition-colors hover:bg-white/[0.07] hover:text-white lg:flex"
            >
              <svg className="size-[18px]" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <rect x="2.5" y="3.5" width="15" height="13" rx="2.5" />
                <path d="M7.5 3.5v13" />
                <path d={slim ? "M11 8l2 2-2 2" : "M13 8l-2 2 2 2"} />
              </svg>
            </button>
          </div>

          {admin ? (
            <nav aria-label={ta("tabs.label")} className="mt-7 flex flex-1 flex-col lg:min-h-0">
              <div className={sideClip}>
                <div ref={setSideList} data-lenis-prevent="" className={sideScroll}>
                  <div className={sideItems}>
                    <p className={`px-2.5 pb-1 text-[13px] font-medium text-white/40 ${slim ? "lg:sr-only" : ""}`}>{ta("title")}</p>
                    {ADMIN_TABS.map((tab) => (
                      <SideLink key={tab.key} href={tab.href} d={tab.d} label={ta(`tabs.${tab.key}`)} on={adminTab === tab.key} slim={slim} />
                    ))}
                  </div>
                </div>
              </div>
              <div className="flex flex-col pt-2">
                <SideLink href="/app" d="M9.5 4L5.5 8l4 4" label={t("shell.backToWorkspace")} on={false} slim={slim} centered />
              </div>
            </nav>
          ) : (
            <nav aria-label={t("shell.sections")} className="mt-7 flex flex-1 flex-col lg:min-h-0">
              <div className={sideClip}>
                <div ref={setSideList} data-lenis-prevent="" className={sideScroll}>
                  <div className={sideItems}>
                    {listed.map((s, i) => {
                      const group = "group" in s ? s.group : null;
                      const prev = listed[i - 1];
                      const starts = group && (!prev || !("group" in prev) || prev.group !== group);
                      return (
                        <Fragment key={s.key}>
                          {starts &&
                            (slim ? (
                              <>
                                <p className="mt-5 px-2.5 pb-1 text-[13px] font-medium text-white/40 lg:hidden">{t(`shell.groups.${group}`)}</p>
                                <span aria-hidden="true" className="mx-3 my-2.5 hidden h-px bg-white/10 lg:block" />
                              </>
                            ) : (
                              <p className="mt-5 px-2.5 pb-1 text-[13px] font-medium text-white/40">{t(`shell.groups.${group}`)}</p>
                            ))}
                          {sectionLink(s)}
                        </Fragment>
                      );
                    })}
                  </div>
                </div>
              </div>
              {settings && <div className="flex flex-col pt-2">{sectionLink(settings)}</div>}
            </nav>
          )}

          <AccountRow slim={slim} account={account} signOut={signOut} />
        </div>
      </aside>

      <div className="min-w-0 flex-1 bg-[#0a0a0a]">
        <header className="sticky top-0 z-30 flex items-center justify-between gap-3 bg-[#0a0a0a] px-4 text-white py-3 sm:px-8 lg:px-10">
          <div className="flex items-center gap-2 lg:hidden">
            <button
              type="button"
              onClick={() => setDrawer(true)}
              aria-label={t("shell.openMenu")}
              aria-expanded={drawer}
              aria-controls="dashboard-drawer"
              className="flex size-9 items-center justify-center rounded-lg text-white/70 transition-colors hover:bg-white/[0.07] hover:text-white"
            >
              <Glyph d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" />
            </button>
            <Link href="/app" aria-label={t("shell.home")}>
              <Wordmark />
            </Link>
          </div>
          <div className="ml-auto flex items-center gap-2">
            {workspace ? (
              // The admin panel belongs to no workspace, so it offers none to switch to.
              !admin && workspace.list.length > 0 && workspace.current && <WorkspaceSwitcher workspace={workspace} switchTo={switchWorkspace} />
            ) : (
              <PreviewOffices />
            )}
          </div>
          {/* The concave corner where the content meets the black frame. */}
          <span
            aria-hidden="true"
            className="pointer-events-none absolute top-full left-0 hidden size-5 lg:block"
            style={{ background: "radial-gradient(circle at 100% 100%, transparent 0 20px, #0a0a0a 20.5px)" }}
          />
        </header>

        <main className="min-h-[calc(100dvh-57px)] bg-white px-5 pt-7 pb-20 sm:px-8 lg:px-10 lg:pt-9">
          <div className="mx-auto max-w-5xl">
            {!admin && banner}
            {children}
          </div>
        </main>
      </div>
    </div>
    {touring && <WelcomeTour open={tourOpen} steps={steps} workspaceName={workspaceName} onClose={closeTour} />}
    </AccountContext.Provider>
  );
}

/** A link in the sidebar, as the workspace sections draw theirs. */
function SideLink({
  href,
  d,
  label,
  on,
  slim,
  centered = false,
}: {
  href: string;
  d: string;
  label: string;
  on: boolean;
  slim: boolean;
  /** In the middle of the sidebar, as the admin panel's way back is. */
  centered?: boolean;
}) {
  return (
    <Link
      href={href}
      aria-current={on ? "page" : undefined}
      title={slim ? label : undefined}
      className={`press relative flex min-w-0 shrink-0 items-center gap-2.5 rounded-lg px-2.5 py-[7px] text-[15px] whitespace-nowrap transition-colors ${
        centered ? "justify-center" : ""
      } ${
        slim ? "lg:justify-center lg:px-0 lg:py-2" : ""
      } ${on ? "bg-white/[0.12] font-medium text-white ring-1 ring-white/15" : "text-white/65 hover:bg-white/[0.07] hover:text-white"}`}
    >
      <span className={on ? "text-white" : "text-white/45"}>
        <Glyph d={d} />
      </span>
      <span className={`min-w-0 truncate ${slim ? "lg:sr-only" : ""}`}>{label}</span>
    </Link>
  );
}

/** What the shell needs to know about the user's workspaces. */
export type ShellWorkspace = {
  list: { id: string; name: string }[];
  /** Null for someone who belongs to no workspace yet. */
  current: string | null;
  role: Role | null;
  /** The current workspace's packs, which decide the sections in one; none for none. */
  packs?: readonly Pack[];
  /** The sections the current workspace chose to show; null or left out for every one. */
  sections?: readonly ChosenSection[] | null;
  /** Whether Ask Writ is on in the current workspace; its section is hidden otherwise. */
  asks?: boolean;
  /** Whether the user may create workspaces. */
  canCreate?: boolean;
  /** Whether the user is a platform admin, who has the admin panel (decision 0076). */
  admin?: boolean;
};

/**
 * The workspace menu in the top bar: the current workspace's name, opening
 * a list of the user's workspaces (choosing one switches to it and opens
 * its home) and, for those who may, a way to create another. It is a
 * button even with one workspace, so creating one is always in reach.
 */
function WorkspaceMenu({
  list,
  current,
  onSwitch,
  canCreate,
  admin = false,
  pending = false,
}: {
  list: { id: string; name: string }[];
  current: string;
  onSwitch: (id: string) => void;
  canCreate: boolean;
  admin?: boolean;
  pending?: boolean;
}) {
  const t = useTranslations("Dashboard.shell");
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const name = list.find((w) => w.id === current)?.name ?? "";

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        disabled={pending}
        aria-expanded={open}
        aria-haspopup="menu"
        aria-label={t("workspaceMenu", { name })}
        className="flex h-9 max-w-[60vw] items-center gap-2 rounded-md border border-white/15 bg-white/[0.08] pr-2.5 pl-3.5 text-[15px] font-medium text-white transition-colors hover:bg-white/[0.12] focus:outline-none focus-visible:ring-2 focus-visible:ring-white/40 disabled:opacity-60 sm:max-w-xs"
      >
        <span className="truncate">{name}</span>
        <Glyph className="size-3.5 shrink-0 text-white/60" d="M4 6l4 4 4-4" />
      </button>

      {open && (
        <div
          role="menu"
          className="absolute top-full right-0 z-50 mt-1.5 w-72 max-w-[85vw] overflow-hidden rounded-xl border border-line bg-white py-1 text-ink shadow-[0_12px_32px_-12px_rgb(15_23_42/0.35)]"
        >
          <p className="px-3 pt-1.5 pb-1 text-[13px] font-medium text-faint">{t("workspaces")}</p>
          {list.map((w) => (
            <button
              key={w.id}
              type="button"
              role="menuitemradio"
              aria-checked={w.id === current}
              onClick={() => {
                setOpen(false);
                if (w.id !== current) onSwitch(w.id);
              }}
              className="flex w-full items-center gap-2 px-3 py-2 text-left text-[15px] text-ink/80 hover:bg-panel hover:text-ink"
            >
              <span className="min-w-0 flex-1 truncate">{w.name}</span>
              {w.id === current && <Glyph className="size-3.5 shrink-0 text-ink" d="M3.5 8.5l3 3 6-7" />}
            </button>
          ))}
          {(canCreate || admin) && (
            <div className="mt-1 border-t border-line/70 pt-1">
              {canCreate && (
                <Link
                  href="/app/new-workspace"
                  role="menuitem"
                  onClick={() => setOpen(false)}
                  className="flex items-center gap-2 px-3 py-2 text-[15px] text-ink/80 hover:bg-panel hover:text-ink"
                >
                  <Glyph className="size-3.5 shrink-0" d="M8 3.5v9M3.5 8h9" />
                  {t("createWorkspace")}
                </Link>
              )}
              {admin && (
                <Link
                  href="/app/admin"
                  role="menuitem"
                  onClick={() => setOpen(false)}
                  className="flex items-center gap-2 px-3 py-2 text-[15px] text-ink/80 hover:bg-panel hover:text-ink"
                >
                  <Glyph className="size-3.5 shrink-0" d="M8 1.5l5.5 2v4c0 3.2-2.4 5.6-5.5 7-3.1-1.4-5.5-3.8-5.5-7v-4z" />
                  {t("adminPanel")}
                </Link>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

/** The app's workspace menu: switching is a server action, and opens the new workspace's home. */
function WorkspaceSwitcher({ workspace, switchTo }: { workspace: ShellWorkspace; switchTo?: (locale: string, id: string) => Promise<ActionResult> }) {
  const te = useTranslations("App.errors");
  const locale = useLocale();
  const [pending, startTransition] = useTransition();
  const change = (id: string) =>
    switchTo &&
    startTransition(async () => {
      const result = await switchTo(locale, id);
      // On success the action redirects, so only a refusal comes back.
      if (!result.ok) toast.error(errorText(te, result.error));
    });
  return <WorkspaceMenu list={workspace.list} current={workspace.current ?? ""} onSwitch={change} canCreate={workspace.canCreate ?? false} admin={workspace.admin ?? false} pending={pending} />;
}

/** The preview's fictional offices: switching changes nothing but the name. */
function PreviewOffices() {
  const [office, setOffice] = useState<string>(offices[0].id);
  return <WorkspaceMenu list={[...offices]} current={office} onSwitch={setOffice} canCreate />;
}
