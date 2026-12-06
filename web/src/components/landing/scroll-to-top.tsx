"use client";

import { useEffect } from "react";

// The home page always opens at the hero, including when a visitor comes
// back to it with the browser's back button from a page they reached
// through the footer. A link to one of its sections (/#built-for) still
// lands on that section.
export function ScrollToTop() {
  useEffect(() => {
    const previous = window.history.scrollRestoration;
    window.history.scrollRestoration = "manual";
    if (!window.location.hash) window.scrollTo({ top: 0, left: 0, behavior: "instant" });
    return () => {
      window.history.scrollRestoration = previous;
    };
  }, []);
  return null;
}
