"use client";

import { ReactLenis } from "lenis/react";
import { usePathname } from "next/navigation";

import "lenis/dist/lenis.css";

// Smooth, eased scrolling on the public pages and in the signed-in app,
// with Lenis. Not in the pages other sites frame. The map keeps the wheel
// for zooming (data-lenis-prevent). Lenis keeps scrolling 1:1 for people who ask for less
// motion, lets menus and lists that scroll by themselves do so, and glides
// to in-page links, stopping below the sticky navbar (it reads the page's
// scroll-padding-top).
export function SmoothScroll() {
  const pathname = usePathname();
  if (!isSmooth(pathname)) return null;
  return <ReactLenis root options={{ autoRaf: true, anchors: true, allowNestedScroll: true, respectReducedMotion: true }} />;
}

/** Whether a path, with its locale ("/en/app/..."), scrolls smoothly. */
export function isSmooth(pathname: string): boolean {
  const [, , , ...rest] = pathname.split("/");
  return rest.at(-1) !== "embed";
}
