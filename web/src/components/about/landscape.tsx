// Hills at dusk above a meadow of wildflowers, drawn in code to look
// painted, in place of a photograph: a sky in horizontal brush streaks
// from lavender to peach, three ranges of hills whose edges wobble like a
// brush's, a meadow of small pink, white and gold dabs in front, and a
// grain over everything like paper. Muted and pastel, so no colour reads
// as a party's. Decorative.

const W = 800;
const H = 500;

/** A small seeded random number generator, so the meadow is the same on every render (and on the server). */
function seeded(seed: number) {
  let a = seed;
  return () => {
    a = (a + 0x6d2b79f5) | 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// The meadow: dabs get bigger and denser towards the bottom, as if nearer.
const FLOWER_COLOURS = ["#f6c6d8", "#ee9fc0", "#fbe3ec", "#ffffff", "#d97aa6", "#f3dca6", "#c9a0d8"];
const flowers = (() => {
  const rand = seeded(20261206);
  const out: { x: number; y: number; rx: number; ry: number; fill: string; opacity: number }[] = [];
  for (let i = 0; i < 1500; i++) {
    const depth = Math.pow(rand(), 0.7); // 0 far (top of the meadow), 1 near
    const y = 404 + depth * (H - 400) + (rand() - 0.5) * 6;
    const size = 0.8 + depth * 3.2 + rand() * 1.2;
    out.push({
      x: rand() * W,
      y,
      rx: size,
      ry: size * (0.55 + rand() * 0.35),
      fill: FLOWER_COLOURS[Math.floor(rand() * FLOWER_COLOURS.length)]!,
      opacity: 0.55 + rand() * 0.45,
    });
  }
  return out;
})();

export function Landscape() {
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="block h-auto w-full" role="presentation" aria-hidden="true" preserveAspectRatio="xMidYMid slice">
      <defs>
        <linearGradient id="about-sky" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#8f88b0" />
          <stop offset="0.3" stopColor="#b8a7c4" />
          <stop offset="0.52" stopColor="#dcc3c8" />
          <stop offset="0.66" stopColor="#f0d7c0" />
        </linearGradient>
        <radialGradient id="about-glow" cx="0.5" cy="0.5" r="0.5">
          <stop offset="0" stopColor="#fbe6cf" stopOpacity="0.85" />
          <stop offset="1" stopColor="#fbe6cf" stopOpacity="0" />
        </radialGradient>
        <linearGradient id="about-meadow" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#6c4a76" />
          <stop offset="1" stopColor="#3d2747" />
        </linearGradient>

        {/* Brush streaks: noise stretched sideways, lightening the sky in long strokes. */}
        <filter id="about-streaks" x="0" y="0" width="100%" height="100%">
          <feTurbulence type="fractalNoise" baseFrequency="0.0018 0.032" numOctaves="4" seed="4" />
          <feColorMatrix values="0 0 0 0 1  0 0 0 0 1  0 0 0 0 1  0 0 0 1.4 -0.55" />
        </filter>
        <filter id="about-streaks-dark" x="0" y="0" width="100%" height="100%">
          <feTurbulence type="fractalNoise" baseFrequency="0.002 0.028" numOctaves="4" seed="11" />
          <feColorMatrix values="0 0 0 0 0.35  0 0 0 0 0.3  0 0 0 0 0.5  0 0 0 1.3 -0.6" />
        </filter>
        {/* Hills with a brush's edge: their outline pushed about by noise. */}
        <filter id="about-brush" x="-5%" y="-10%" width="110%" height="130%">
          <feTurbulence type="fractalNoise" baseFrequency="0.018 0.06" numOctaves="3" seed="7" result="noise" />
          <feDisplacementMap in="SourceGraphic" in2="noise" scale="22" xChannelSelector="R" yChannelSelector="G" />
        </filter>
        {/* Paper grain over the whole picture. */}
        <filter id="about-grain" x="0" y="0" width="100%" height="100%">
          <feTurbulence type="fractalNoise" baseFrequency="0.85" numOctaves="2" seed="2" />
          <feColorMatrix values="0 0 0 0 0  0 0 0 0 0  0 0 0 0 0  0 0 0 -1.1 0.62" />
        </filter>
      </defs>

      {/* Sky, streaked lighter and darker. */}
      <rect width={W} height={H} fill="url(#about-sky)" />
      <rect width={W} height="340" filter="url(#about-streaks-dark)" opacity="0.3" />
      <rect width={W} height="340" filter="url(#about-streaks)" opacity="0.45" />
      <ellipse cx="430" cy="285" rx="420" ry="70" fill="url(#about-glow)" />

      {/* Three ranges of hills, darker and more violet as they come forward. */}
      <g filter="url(#about-brush)">
        <path d="M-20 300 C 70 270, 140 250, 230 268 S 360 226, 450 248 S 600 214, 690 240 S 790 250, 820 246 V 360 H -20 Z" fill="#a898bf" opacity="0.9" />
        <path d="M-20 322 C 60 296, 150 282, 240 300 S 380 270, 470 292 S 620 268, 720 288 S 800 296, 820 292 V 380 H -20 Z" fill="#8a6f9f" />
        <path d="M-20 360 C 80 340, 170 330, 270 346 S 430 324, 530 340 S 700 322, 820 338 V 420 H -20 Z" fill="#6f527f" />
      </g>

      {/* The meadow and its flowers. */}
      <path d="M-20 400 C 120 390, 260 400, 400 396 S 660 386, 820 394 V 520 H -20 Z" fill="url(#about-meadow)" filter="url(#about-brush)" />
      <g>
        {flowers.map((f, i) => (
          <ellipse key={i} cx={f.x.toFixed(1)} cy={f.y.toFixed(1)} rx={f.rx.toFixed(2)} ry={f.ry.toFixed(2)} fill={f.fill} opacity={f.opacity.toFixed(2)} />
        ))}
      </g>

      {/* Grain. */}
      <rect width={W} height={H} filter="url(#about-grain)" opacity="0.18" />
    </svg>
  );
}
