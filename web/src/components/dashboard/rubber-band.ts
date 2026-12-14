"use client";

import { useEffect, type RefObject } from "react";

// A rubber-band bounce at the ends of the page, for the app's content:
// scrolling on past the top or the bottom pulls the content a little way
// (harder the further it goes, up to MAX), and letting go springs it back.
// The sidebar and top bar stay put. Off for people who ask for less motion,
// for sideways and pinch gestures, and while a part of the page that
// scrolls by itself (a list, a menu, the map) can still scroll that way.

const MAX = 80; // The furthest the content moves, in pixels.
const GIVE = 220; // How quickly the pull stiffens: higher gives more.
const RELEASE_AFTER = 120; // Milliseconds without a wheel event before it springs back.

export function useRubberBand(ref: RefObject<HTMLElement | null>) {
  useEffect(() => {
    const el = ref.current;
    if (!el || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;

    let pull = 0; // Wheel distance past the end: negative above the top, positive below the bottom.
    let frame = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const offset = () => Math.sign(pull) * MAX * (1 - Math.exp(-Math.abs(pull) / GIVE));
    const paint = () => {
      frame = 0;
      el.style.transition = "none";
      el.style.transform = `translate3d(0, ${-offset()}px, 0)`;
    };
    const release = () => {
      pull = 0;
      el.style.transition = "transform 650ms cubic-bezier(0.25, 1.4, 0.4, 1)";
      el.style.transform = "translate3d(0, 0, 0)";
    };
    // Once back in place, no transform at all: one would change how fixed
    // things inside the content are placed.
    const settle = (e: TransitionEvent) => {
      if (e.target !== el || e.propertyName !== "transform" || pull !== 0) return;
      el.style.transition = "";
      el.style.transform = "";
    };

    const onWheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaX) > Math.abs(e.deltaY) || e.deltaY === 0) return;
      if (scrollsItself(e.target, e.deltaY)) return;
      const end = document.documentElement.scrollHeight - window.innerHeight;
      const pastTop = window.scrollY <= 0 && e.deltaY < 0;
      const pastBottom = window.scrollY >= end - 1 && e.deltaY > 0;
      if (pull === 0 && !pastTop && !pastBottom) return;
      const next = pull + e.deltaY;
      // Scrolling back towards the page takes the pull away, never past it.
      pull = pull !== 0 && Math.sign(next) !== Math.sign(pull) ? 0 : next;
      if (!frame) frame = requestAnimationFrame(paint);
      clearTimeout(timer);
      timer = setTimeout(release, RELEASE_AFTER);
    };

    window.addEventListener("wheel", onWheel, { passive: true });
    el.addEventListener("transitionend", settle);
    return () => {
      window.removeEventListener("wheel", onWheel);
      el.removeEventListener("transitionend", settle);
      cancelAnimationFrame(frame);
      clearTimeout(timer);
      el.style.transition = "";
      el.style.transform = "";
    };
  }, [ref]);
}

/** Whether something between the target and the page scrolls by itself, and can still go this way. */
function scrollsItself(target: EventTarget | null, dy: number): boolean {
  for (let node = target instanceof Element ? target : null; node && node !== document.body; node = node.parentElement) {
    if (node.hasAttribute("data-lenis-prevent")) return true;
    const { overflowY } = getComputedStyle(node);
    if (overflowY !== "auto" && overflowY !== "scroll") continue;
    if (node.scrollHeight <= node.clientHeight) continue;
    const canUp = node.scrollTop > 0;
    const canDown = node.scrollTop + node.clientHeight < node.scrollHeight - 1;
    if ((dy < 0 && canUp) || (dy > 0 && canDown)) return true;
  }
  return false;
}
