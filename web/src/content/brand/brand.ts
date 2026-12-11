// What the brand page shows that reads the same in both languages:
// colours, type sizes and the files in public/brand. The words are in
// messages under Brand.

export const SECTIONS = ["overview", "logo", "misuse", "mark", "colour", "type", "icons", "illustration", "voice", "naming", "downloads"] as const;

export type Swatch = { key: string; hex: string };

/** The site's own colours (globals.css; brand.test.ts checks they match). */
export const CORE = [
  { key: "ink", hex: "#000000" },
  { key: "accent", hex: "#2C6A8F" },
  { key: "slate", hex: "#3B4650" },
] as const satisfies Swatch[];

/** The skies behind the landing page's pictures, at their deepest. */
export const SKIES = [
  { key: "sky", hex: "#AFD7ED" },
  { key: "skySoft", hex: "#EBF4FA" },
  { key: "dawn", hex: "#F4D6BE" },
  { key: "lavender", hex: "#D6CEEE" },
  { key: "sage", hex: "#CCE0CC" },
] as const satisfies Swatch[];

export const GRADIENT = [
  ["#AFD7ED", 0],
  ["#C4E2F1", 25],
  ["#D9EDFD", 50],
  ["#EEF5FB", 75],
  ["#FDF1E6", 100],
] as const;

export const gradient = (direction: string) => `linear-gradient(${direction}, ${GRADIENT.map(([hex, at]) => `${hex} ${at}%`).join(", ")})`;

/** A colour's red, green and blue, 0 to 255. */
export function rgb(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function luminance(hex: string): number {
  const [r, g, b] = rgb(hex).map((v) => {
    const c = v / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The contrast between two colours, as WCAG counts it: 1 to 21. */
export function contrast(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** The text colour that reads best on a colour, and its contrast. */
export function bestText(hex: string): { text: "#FFFFFF" | "#000000"; ratio: number } {
  const [white, black] = [contrast(hex, "#FFFFFF"), contrast(hex, "#000000")];
  return white > black ? { text: "#FFFFFF", ratio: white } : { text: "#000000", ratio: black };
}

export const file = (name: string) => `/brand/${name}`;
export const KIT = { file: "writ-brand-kit.zip" };
export const LOGOS = { logo: "writ-logo.png", white: "writ-logo-white.png", mark: "writ-mark.png", wordmark: "writ-wordmark.png" } as const;
export const SOCIAL = [
  { key: "profile", file: "writ-profile.png", width: 1080, height: 1080 },
  { key: "x", file: "writ-x-header.png", width: 1500, height: 500 },
  { key: "facebook", file: "writ-facebook-cover.png", width: 1640, height: 624 },
  { key: "linkedin", file: "writ-linkedin-cover.png", width: 2256, height: 382 },
] as const;
