"use client";

import { useTranslations } from "next-intl";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";

import { Pill } from "@/components/ui/pill";

import { Container, SectionTitle } from "./container";
import { FluidDashboard } from "./fluid-dashboard";
import { PixelEdge } from "./pixel-edge";
import { useStart } from "./start";

// The home page's tour of Writ, on black: a heading and two buttons, then the
// features page's six core screens as a numbered list on the left and
// the open one on the right, as it really looks (the app's own view with
// fictional data, /[locale]/preview/<screen>, on its sky). Choosing an item
// opens it; a link to #<screen> (such as /#casework) opens it too. The
// first two screens load with the page and the rest once the section comes
// near, so each is ready before it is reached. The new screen fades in over
// the old one, which goes only once it is covered; the open item's number
// and line unfold rather than jump.
//
// On large screens the list and the screen stay pinned under the navbar
// while the page scrolls through the six, one per stretch of scrolling,
// then let go after the last. There, choosing an item, or a link to one,
// scrolls to its stretch. Phones keep the plain list.

const SCREENS = ["contacts", "casework", "email", "inbox", "events", "tasks"] as const;
type Screen = (typeof SCREENS)[number];
const SKIES: Record<Screen, string> = {
  contacts: "bg-sky",
  casework: "bg-haze",
  email: "bg-dawn",
  inbox: "bg-lavender",
  events: "bg-sage",
  tasks: "bg-dusk",
};

const isScreen = (s: string): s is Screen => (SCREENS as readonly string[]).includes(s);

/** The navbar's height (sticky, h-16): the pinned part sits just under it. */
const NAV = 64;
/** Scrolling each screen takes, as a share of the window's height. */
const STEP = 0.7;

export function Walkthrough() {
  const t = useTranslations("Landing.walkthrough");
  const screens = useTranslations("Features.screens");
  const nav = useTranslations("Landing.nav");
  const start = useStart();
  const [open, setOpen] = useState<Screen>("contacts");
  const [loaded, setLoaded] = useState<Set<Screen>>(() => new Set(["contacts", "casework"]));
  const [pinned, setPinned] = useState(false);
  const track = useRef<HTMLDivElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const section = useRef<HTMLElement>(null);

  const show = useCallback((s: Screen) => {
    setOpen(s);
    setLoaded((prev) => (prev.has(s) ? prev : new Set(prev).add(s)));
  }, []);

  // Every screen, once the section is within a window's height of view.
  useEffect(() => {
    const t = track.current;
    if (!t) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setLoaded(new Set(SCREENS));
          io.disconnect();
        }
      },
      { rootMargin: "100% 0px" },
    );
    io.observe(t);
    return () => io.disconnect();
  }, []);

  // The section is black and the navbar see-through with black text: while
  // the section is under the navbar, the navbar turns white (data-nav-dark
  // on <html>, read by the header).
  useEffect(() => {
    const el = section.current;
    if (!el) return;
    const root = document.documentElement;
    let frame = 0;
    const check = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const r = el.getBoundingClientRect();
        if (r.top < NAV && r.bottom > 0) root.dataset.navDark = "";
        else delete root.dataset.navDark;
      });
    };
    check();
    window.addEventListener("scroll", check, { passive: true });
    window.addEventListener("resize", check);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", check);
      window.removeEventListener("resize", check);
      delete root.dataset.navDark;
    };
  }, []);

  // Pinned only on large screens (Tailwind's lg).
  useEffect(() => {
    const mq = window.matchMedia("(min-width: 1024px)");
    const apply = () => setPinned(mq.matches);
    apply();
    mq.addEventListener("change", apply);
    return () => mq.removeEventListener("change", apply);
  }, []);

  // How far the pinned stretch has been scrolled, from 0 to its length.
  const range = useCallback(() => {
    const t = track.current;
    const st = stage.current;
    if (!t || !st) return null;
    return { top: t.getBoundingClientRect().top + window.scrollY - NAV, length: Math.max(1, t.offsetHeight - st.offsetHeight) };
  }, []);

  // While pinned, the scroll position chooses the screen.
  useEffect(() => {
    if (!pinned) return;
    let frame = 0;
    const onScroll = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const r = range();
        if (!r) return;
        const progress = (window.scrollY - r.top) / r.length;
        const i = Math.min(SCREENS.length - 1, Math.max(0, Math.floor(progress * SCREENS.length)));
        show(SCREENS[i] ?? "contacts");
      });
    };
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
    };
  }, [pinned, range, show]);

  // Choosing a screen: when pinned, scroll to the middle of its stretch
  // (the scroll then opens it); otherwise open it.
  const choose = useCallback(
    (s: Screen) => {
      const r = pinned ? range() : null;
      if (!r) return show(s);
      const i = SCREENS.indexOf(s);
      const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      window.scrollTo({ top: r.top + ((i + 0.5) / SCREENS.length) * r.length, behavior: reduce ? "auto" : "smooth" });
    },
    [pinned, range, show],
  );

  // A link to one of the screens (#casework) chooses it.
  useEffect(() => {
    const fromHash = () => {
      const h = window.location.hash.slice(1);
      if (isScreen(h)) choose(h);
    };
    fromHash();
    window.addEventListener("hashchange", fromHash);
    return () => window.removeEventListener("hashchange", fromHash);
  }, [choose]);

  return (
    <>
    <section ref={section} id="walkthrough" className="bg-ink py-24 text-white lg:py-32">
      <Container>
        <div className="mx-auto flex max-w-[860px] flex-col items-center text-center">
          <SectionTitle>
            {t("title1")}
            <br />
            <span className="text-white/45">{t("title2")}</span>
          </SectionTitle>
          <p className="mt-6 max-w-[600px] text-[17px] leading-[26px] text-white/65">{t("subtitle")}</p>
          <div className="mt-9 flex flex-wrap justify-center gap-3">
            <Pill variant="solid-inverse" size="lg" href={start.href}>
              {start.label}
            </Pill>
            <Pill variant="outline-inverse" size="lg" href="/demo">
              {nav("demo")}
            </Pill>
          </div>
        </div>

        {/* Tall on large screens: one stretch of scrolling per screen,
            while the stage inside stays pinned under the navbar. */}
        <div
          ref={track}
          className="mt-16 lg:mt-12"
          style={pinned ? { height: `calc(100dvh - ${NAV}px + ${SCREENS.length * STEP * 100}vh)` } : undefined}
        >
        <div
          ref={stage}
          className="grid items-center gap-10 lg:sticky lg:grid-cols-[minmax(0,5fr)_minmax(0,9fr)] lg:gap-14"
          style={pinned ? { top: NAV, height: `calc(100dvh - ${NAV}px)` } : undefined}
        >
          <ol className="border-l border-white/15">
            {SCREENS.map((s, i) => {
              const on = s === open;
              return (
                <li key={s} id={pinned ? undefined : s} className="relative scroll-mt-24">
                  <span
                    aria-hidden="true"
                    className={`absolute inset-y-0 -left-px w-[2px] origin-top bg-white transition-transform duration-500 ease-out motion-reduce:transition-none ${on ? "scale-y-100" : "scale-y-0"}`}
                  />
                  <button
                    type="button"
                    onClick={() => choose(s)}
                    aria-expanded={on}
                    aria-controls={`walkthrough-${s}`}
                    className={`group block w-full py-4 pr-2 pl-6 text-left sm:pl-9 ${on ? "" : "cursor-pointer"}`}
                  >
                    <Unfold on={on}>
                      <span className="block pb-2 font-mono text-[13px] text-white/45">{String(i + 1).padStart(2, "0")}</span>
                    </Unfold>
                    <span
                      className={`block text-[24px] leading-[1.15] tracking-[-0.02em] transition-colors duration-500 sm:text-[28px] ${
                        on ? "text-white" : "text-white/40 group-hover:text-white/70"
                      }`}
                    >
                      {screens(`${s}.eyebrow`)}
                    </span>
                  </button>
                  <Unfold on={on} id={`walkthrough-${s}`}>
                    <p className="max-w-[400px] pr-2 pb-5 pl-6 text-[17px] leading-[25px] text-white/65 sm:pl-9">{screens(`${s}.title`)}</p>
                  </Unfold>
                </li>
              );
            })}
          </ol>

          {/* Every screen loaded so far, stacked in one cell. The open one
              fades in on top; the others go once it covers them. */}
          <div aria-hidden="true" className="grid">
            {SCREENS.filter((s) => loaded.has(s)).map((s) => (
              <div
                key={s}
                className={`${SKIES[s]} rounded-[24px] p-3 transition-opacity ease-out [grid-area:1/1] motion-reduce:transition-none sm:p-6 lg:p-8 ${
                  s === open ? "z-10 opacity-100 duration-500" : "z-0 opacity-0 delay-500 duration-0"
                }`}
              >
                <FluidDashboard path={`/preview/${s}`} />
              </div>
            ))}
          </div>
        </div>
        </div>
      </Container>
    </section>
    {/* The black dissolving into the page below. */}
    <PixelEdge />
    </>
  );
}

/** Content that opens and closes by growing and shrinking its height, fading as it goes. */
function Unfold({ on, id, children }: { on: boolean; id?: string; children: ReactNode }) {
  return (
    <div
      id={id}
      aria-hidden={!on}
      className={`grid transition-[grid-template-rows,opacity] duration-500 ease-out motion-reduce:transition-none ${
        on ? "grid-rows-[1fr] opacity-100" : "grid-rows-[0fr] opacity-0"
      }`}
    >
      <div className="overflow-hidden">{children}</div>
    </div>
  );
}
