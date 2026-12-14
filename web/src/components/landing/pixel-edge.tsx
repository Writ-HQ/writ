"use client";

import { useEffect, useRef } from "react";

// A black section (or another colour: color) dissolving into the white page below it: rows of small
// squares under its bottom edge, thick at the top and thinning out, in
// shades from black to pale grey, a few changing at a time so the edge
// flickers. Drawn on a canvas, only while on screen; still for people who
// ask for less motion. Decoration only: screen readers skip it.

/** Size of a square, in CSS pixels. */
const CELL = 12;
/** Chance that a square is drawn, row by row from the top. */
const DENSITY = [0.78, 0.5, 0.26, 0.1, 0.04];
/** Shades of black (opacity), darker ones likelier near the top. */
const SHADES = [1, 0.62, 0.38, 0.16];
/** Share of squares redrawn on each tick, and how often a tick comes. */
const CHURN = 0.025;
const TICK_MS = 140;

function roll(row: number): number {
  // 0 for none, otherwise an opacity.
  if (Math.random() >= (DENSITY[row] ?? 0)) return 0;
  // Near the top the dark shades win; further down the pale ones do.
  const lean = row / (DENSITY.length - 1);
  const i = Math.min(SHADES.length - 1, Math.floor(Math.pow(Math.random(), 1.4 - lean) * SHADES.length));
  return SHADES[i] ?? 0;
}

/** color: the squares' colour as "r g b" (black by default); their shades are opacities of it. */
export function PixelEdge({ className = "", color = "0 0 0" }: { className?: string; color?: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const el = canvas.current;
    const ctx = el?.getContext("2d");
    if (!el || !ctx) return;
    const rows = DENSITY.length;
    let cols = 0;
    let cells: number[] = [];
    let timer = 0;
    let visible = false;
    const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    const paint = (i: number) => {
      const x = (i % cols) * CELL;
      const y = Math.floor(i / cols) * CELL;
      ctx.clearRect(x, y, CELL, CELL);
      const a = cells[i] ?? 0;
      if (a > 0) {
        ctx.fillStyle = `rgb(${color} / ${a})`;
        ctx.fillRect(x, y, CELL, CELL);
      }
    };

    const size = () => {
      const dpr = window.devicePixelRatio || 1;
      const width = el.clientWidth;
      cols = Math.ceil(width / CELL);
      el.width = Math.round(width * dpr);
      el.height = Math.round(rows * CELL * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      cells = Array.from({ length: rows * cols }, (_, i) => roll(Math.floor(i / cols)));
      cells.forEach((_, i) => paint(i));
    };

    const tick = () => {
      const n = Math.max(1, Math.round(cells.length * CHURN));
      for (let k = 0; k < n; k++) {
        const i = Math.floor(Math.random() * cells.length);
        cells[i] = roll(Math.floor(i / cols));
        paint(i);
      }
    };

    const run = () => {
      window.clearInterval(timer);
      if (visible && !still) timer = window.setInterval(tick, TICK_MS);
    };

    size();
    const ro = new ResizeObserver(size);
    ro.observe(el);
    const io = new IntersectionObserver(([e]) => {
      visible = !!e?.isIntersecting;
      run();
    });
    io.observe(el);
    return () => {
      window.clearInterval(timer);
      ro.disconnect();
      io.disconnect();
    };
  }, [color]);

  return <canvas ref={canvas} aria-hidden="true" className={`block w-full ${className}`} style={{ height: DENSITY.length * CELL }} />;
}
