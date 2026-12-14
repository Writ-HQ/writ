"use client";

import { useEffect } from "react";

// A rubber-band bounce for the sidebar's list of links: scrolling on past
// its top or bottom pulls the links a little way (harder the further it
// goes, up to MAX), and letting go springs them back. The page itself does
// not bounce, and a wheel over the sidebar never scrolls the page behind
// it. Only beside the page (wide screens), where the list scrolls by
// itself; off for people who ask for less motion and for sideways and
// pinch gestures.

const MAX = 80; // The furthest the links move, in pixels.
const GIVE = 220; // How quickly the pull stiffens: higher gives more.
const RELEASE_AFTER = 120; // Milliseconds without a wheel event before it springs back.

/** Bounces the first child of box, the scrolling list, at the list's ends. */
export function useRubberBand(box: HTMLElement | null) {
  useEffect(() => {
    const el = box?.firstElementChild;
    if (!box || !(el instanceof HTMLElement) || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const wide = window.matchMedia("(min-width: 1024px)");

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
    // Once back in place, no transform at all.
    const settle = (e: TransitionEvent) => {
      if (e.target !== el || e.propertyName !== "transform" || pull !== 0) return;
      el.style.transition = "";
      el.style.transform = "";
    };

    const onWheel = (e: WheelEvent) => {
      if (!wide.matches || e.ctrlKey || Math.abs(e.deltaX) > Math.abs(e.deltaY) || e.deltaY === 0) return;
      const end = box.scrollHeight - box.clientHeight;
      const pastTop = box.scrollTop <= 0 && e.deltaY < 0;
      const pastBottom = box.scrollTop >= end - 1 && e.deltaY > 0;
      if (pull === 0 && !pastTop && !pastBottom) return;
      // The list is at its end: keep the wheel from scrolling the page.
      e.preventDefault();
      const next = pull + e.deltaY;
      // Scrolling back towards the list takes the pull away, never past it.
      pull = pull !== 0 && Math.sign(next) !== Math.sign(pull) ? 0 : next;
      if (!frame) frame = requestAnimationFrame(paint);
      clearTimeout(timer);
      timer = setTimeout(release, RELEASE_AFTER);
    };

    box.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("transitionend", settle);
    return () => {
      box.removeEventListener("wheel", onWheel);
      el.removeEventListener("transitionend", settle);
      cancelAnimationFrame(frame);
      clearTimeout(timer);
      el.style.transition = "";
      el.style.transform = "";
    };
  }, [box]);
}
