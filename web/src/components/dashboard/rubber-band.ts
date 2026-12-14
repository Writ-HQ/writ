"use client";

import { useEffect } from "react";

// A rubber-band bounce for the sidebar's list of links: scrolling on past
// its top or bottom pulls the list a little way (harder the further it
// goes, up to MAX), and letting go springs it back. A trackpad's momentum
// that reaches an end bounces off it at once rather than holding the pull.
// The page itself does not bounce. Only beside the page (wide screens);
// off for people who ask for less motion and for sideways and pinch
// gestures.
//
// What moves is the scrolling box itself, inside a parent that clips it:
// moving what is inside the box would change how far it can scroll, and
// the browser would scroll it back. The listener never blocks scrolling:
// the box's overscroll-behavior keeps the page behind it still.

const MAX = 80; // The furthest the list moves, in pixels.
const GIVE = 220; // How quickly the pull stiffens: higher gives more.
const HOLD = 100; // Milliseconds without a wheel event before it springs back.
const QUIET = 200; // Milliseconds without a wheel event that end a gesture.
const STIFFNESS = 260; // The spring back: how hard it pulls...
const DAMPING = 24; // ...and how soon it settles (a little under critical, so it overshoots a touch).

const toPos = (pull: number) => Math.sign(pull) * MAX * (1 - Math.exp(-Math.abs(pull) / GIVE));
const toPull = (pos: number) => -Math.sign(pos) * GIVE * Math.log(1 - Math.min(Math.abs(pos), MAX - 0.5) / MAX);

/** Bounces box, a scrolling element whose parent clips it, at its ends. */
export function useRubberBand(box: HTMLElement | null) {
  useEffect(() => {
    if (!box || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const wide = window.matchMedia("(min-width: 1024px)");

    let pull = 0; // Wheel distance past the end: negative above the top, positive below the bottom.
    let pos = 0; // How far the list is moved, in pixels (positive: up).
    let speed = 0; // Pixels a second, while springing back.
    let held = false; // Following the wheel, rather than springing back.
    let spent = false; // This gesture has bounced: the rest of its momentum is ignored.
    let lastWheel = 0;
    let lastDelta = 0;
    let peak = 0; // The gesture's largest step so far.
    let slowing = 0; // Steps in a row no larger than the one before.
    let frame = 0;
    let lastFrame = 0;

    const draw = () => {
      box.style.transform = pos === 0 ? "" : `translate3d(0, ${-Math.max(-MAX, Math.min(MAX, pos))}px, 0)`;
    };
    const tick = (now: number) => {
      const dt = Math.min((now - lastFrame) / 1000, 1 / 30);
      lastFrame = now;
      if (held && now - lastWheel > HOLD) held = false;
      if (!held) {
        speed += (-STIFFNESS * pos - DAMPING * speed) * dt;
        pos += speed * dt;
        if (Math.abs(pos) < 0.3 && Math.abs(speed) < 6) {
          pos = speed = pull = 0;
          draw();
          frame = 0;
          return;
        }
      }
      draw();
      frame = requestAnimationFrame(tick);
    };

    const onWheel = (e: WheelEvent) => {
      if (!wide.matches || e.ctrlKey || Math.abs(e.deltaX) > Math.abs(e.deltaY) || e.deltaY === 0) return;
      const dy = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaMode === 2 ? e.deltaY * box.clientHeight : e.deltaY;
      const now = performance.now();
      if (now - lastWheel > QUIET) {
        spent = false;
        peak = slowing = lastDelta = 0;
      }
      lastWheel = now;
      // Once the fingers leave the pad, momentum's steps only shrink.
      peak = Math.max(peak, Math.abs(dy));
      slowing = Math.abs(dy) <= Math.abs(lastDelta) && Math.abs(dy) < peak * 0.9 ? slowing + 1 : 0;
      lastDelta = dy;
      if (spent) return;

      const end = box.scrollHeight - box.clientHeight;
      const pastTop = box.scrollTop <= 0 && dy < 0;
      const pastBottom = box.scrollTop >= end - 1 && dy > 0;
      if (pos === 0 && !pastTop && !pastBottom) return;
      if (!held) {
        // Catch it wherever it is, even halfway back.
        pull = toPull(pos);
        held = true;
      }
      const next = pull + dy;
      // Scrolling back towards the list takes the pull away, never past it.
      pull = pull !== 0 && Math.sign(next) !== Math.sign(pull) ? 0 : next;
      pos = toPos(pull);
      if (slowing >= 5) {
        // Momentum reached the end: bounce off it now.
        held = false;
        spent = true;
        speed = Math.sign(dy) * Math.min(Math.abs(dy) * 40, 1200);
      } else if (pull === 0) {
        held = false;
        speed = 0;
      }
      if (!frame) {
        lastFrame = now;
        frame = requestAnimationFrame(tick);
      }
    };

    box.addEventListener("wheel", onWheel, { passive: true });
    return () => {
      box.removeEventListener("wheel", onWheel);
      cancelAnimationFrame(frame);
      box.style.transform = "";
    };
  }, [box]);
}
