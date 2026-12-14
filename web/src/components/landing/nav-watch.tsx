"use client";

import { useEffect } from "react";

// Hides the navbar once the footer reaches it: sets data-nav-hidden on
// <html> while the footer's top is above the navbar's bottom (64px), and
// the header slides up out of view (header.tsx). Renders nothing; does
// nothing on a page without a footer.

const NAV = 64;

export function NavWatch() {
  useEffect(() => {
    const footer = document.querySelector("footer");
    if (!footer) return;
    const root = document.documentElement;
    let frame = 0;
    const check = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        if (footer.getBoundingClientRect().top < NAV) root.dataset.navHidden = "";
        else delete root.dataset.navHidden;
      });
    };
    check();
    window.addEventListener("scroll", check, { passive: true });
    window.addEventListener("resize", check);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", check);
      window.removeEventListener("resize", check);
      delete root.dataset.navHidden;
    };
  }, []);
  return null;
}
