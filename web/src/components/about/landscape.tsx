// A lake among hills at dusk, drawn in code in place of a photograph: a
// sky from lavender to peach, a low sun, two ranges of hills, the lake
// holding the sky's light, and a shore of pines in front. Muted and
// pastel, so no colour reads as a party's. Decorative.

// Pines along the shore: x position, height and width, fixed so the
// picture is the same on every render.
const PINES: [number, number, number][] = [
  [-4, 58, 22], [12, 44, 18], [26, 66, 24], [44, 50, 20], [58, 38, 16], [70, 56, 22],
  [96, 34, 14], [108, 46, 18], [520, 40, 16], [536, 62, 24], [554, 48, 20], [570, 70, 26],
  [590, 52, 20], [606, 40, 16], [620, 60, 22], [640, 46, 18], [654, 68, 24], [674, 50, 20],
  [690, 36, 14], [702, 58, 22], [722, 44, 18], [736, 64, 24], [754, 50, 20], [770, 72, 26],
  [790, 54, 22],
];

function pine([x, h, w]: [number, number, number]) {
  const base = 412;
  // Three tiers, each narrower and higher, so the tree reads as a pine.
  const tier = (top: number, bottom: number, half: number) => `M${x} ${base - top} L${x + half} ${base - bottom} L${x - half} ${base - bottom} Z`;
  return tier(h, h * 0.45, w * 0.32) + tier(h * 0.72, h * 0.18, w * 0.42) + tier(h * 0.45, 0, w * 0.5) + `M${x - 1.5} ${base} h3 v-6 h-3 Z`;
}

export function Landscape() {
  return (
    <svg viewBox="0 0 800 500" className="block h-auto w-full" role="presentation" aria-hidden="true" preserveAspectRatio="xMidYMid slice">
      <defs>
        <linearGradient id="about-sky" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#5d5a8a" />
          <stop offset="0.38" stopColor="#9c8db4" />
          <stop offset="0.62" stopColor="#d9b3bd" />
          <stop offset="0.78" stopColor="#f2cda9" />
        </linearGradient>
        <radialGradient id="about-sun" cx="0.5" cy="0.5" r="0.5">
          <stop offset="0" stopColor="#fff3dc" stopOpacity="0.95" />
          <stop offset="0.35" stopColor="#ffe2bd" stopOpacity="0.55" />
          <stop offset="1" stopColor="#ffe2bd" stopOpacity="0" />
        </radialGradient>
        <linearGradient id="about-lake" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#e9c2b0" />
          <stop offset="0.35" stopColor="#a991b2" />
          <stop offset="1" stopColor="#4a4472" />
        </linearGradient>
        <linearGradient id="about-haze" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#ffffff" stopOpacity="0" />
          <stop offset="1" stopColor="#ffffff" stopOpacity="0.18" />
        </linearGradient>
      </defs>

      <rect width="800" height="500" fill="url(#about-sky)" />
      {/* Thin streaks of cloud. */}
      <g fill="#ffffff" opacity="0.14">
        <ellipse cx="190" cy="120" rx="170" ry="7" />
        <ellipse cx="560" cy="90" rx="210" ry="6" />
        <ellipse cx="420" cy="170" rx="150" ry="5" />
        <ellipse cx="660" cy="200" rx="120" ry="4" />
      </g>
      <circle cx="430" cy="300" r="150" fill="url(#about-sun)" />

      {/* Far hills, then nearer ones, darker as they come forward. */}
      <path d="M0 300 C 80 262, 150 250, 230 276 S 380 236, 470 262 S 640 230, 720 258 S 790 270, 800 266 V 330 H 0 Z" fill="#9a88b2" />
      <path d="M0 316 C 60 292, 130 286, 200 304 S 330 282, 400 306 S 520 290, 600 300 S 740 280, 800 296 V 330 H 0 Z" fill="#7a6a9c" />
      <rect y="250" width="800" height="80" fill="url(#about-haze)" />

      {/* The lake, with the sun's path across it. */}
      <rect y="328" width="800" height="172" fill="url(#about-lake)" />
      <g fill="#fff1dc">
        <rect x="380" y="336" width="100" height="2.5" rx="1.25" opacity="0.6" />
        <rect x="400" y="348" width="64" height="2" rx="1" opacity="0.5" />
        <rect x="392" y="362" width="84" height="2" rx="1" opacity="0.4" />
        <rect x="414" y="378" width="40" height="1.5" rx="0.75" opacity="0.35" />
        <rect x="404" y="396" width="56" height="1.5" rx="0.75" opacity="0.25" />
      </g>

      {/* The near shore and its pines. */}
      <path d="M0 412 C 120 404, 220 418, 330 426 S 560 404, 800 410 V 500 H 0 Z" fill="#2b2443" />
      <path d={PINES.map(pine).join(" ")} fill="#2b2443" />
    </svg>
  );
}
