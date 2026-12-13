"use client";

import { useLocale } from "next-intl";
import { useEffect, useRef, useState } from "react";

import { Card } from "./mocks";

// The whole dashboard (/[locale]/preview, fictional data), or one of its
// feature screens (`path`, such as /preview/casework), as a picture that
// fills the width it is given: a 1280 x 960 window scaled to fit, so every
// part of it shows at any screen size. Taller than the home page's 828, so
// the sidebar's every section fits above the account at its foot. Like DashboardPreview, it cannot be
// focused or clicked, and screen readers skip it.

const WIDTH = 1280;
const HEIGHT = 960;

export function FluidDashboard({ path = "/preview", className = "" }: { path?: `/preview${string}`; className?: string }) {
  const locale = useLocale();
  const box = useRef<HTMLDivElement>(null);
  const [scale, setScale] = useState(0);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const fit = () => setScale(el.clientWidth / WIDTH);
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  return (
    <Card className={`overflow-hidden ${className}`}>
      <div ref={box} className="relative w-full" style={{ aspectRatio: `${WIDTH} / ${HEIGHT}` }}>
        {scale > 0 ? (
          <iframe
            src={`/${locale}${path}`}
            title=""
            tabIndex={-1}
            aria-hidden="true"
            inert
            scrolling="no"
            className="pointer-events-none absolute top-0 left-0 origin-top-left border-0"
            style={{ width: WIDTH, height: HEIGHT, transform: `scale(${scale})` }}
          />
        ) : null}
      </div>
    </Card>
  );
}
