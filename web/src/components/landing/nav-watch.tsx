"use client";

import { useEffect } from "react";

// Watches what is under the navbar and tells the header (header.tsx)
// through attributes on <html>:
// - data-nav-dark while a black section (marked data-nav-dark-section,
//   such as the walkthrough and Security) is under it: its words, logo and
//   buttons turn white;
// - data-nav-hidden once the footer reaches it (its top above the navbar's
//   bottom, 64px): it slides up out of view.
// Renders nothing.

const NAV = 64;

export function NavWatch() {
  useEffect(() => {
    const root = document.documentElement;
    let frame = 0;
    const check = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const footer = document.querySelector("footer");
        if (footer && footer.getBoundingClientRect().top < NAV) root.dataset.navHidden = "";
        else delete root.dataset.navHidden;
        const dark = Array.from(document.querySelectorAll("[data-nav-dark-section]")).some((el) => {
          const r = el.getBoundingClientRect();
          return r.top < NAV && r.bottom > 0;
        });
        if (dark) root.dataset.navDark = "";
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
      delete root.dataset.navHidden;
      delete root.dataset.navDark;
    };
  }, []);
  return null;
}
