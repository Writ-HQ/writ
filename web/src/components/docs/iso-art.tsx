import type { ReactNode } from "react";

// The documentation's line drawings: boxes and cards in isometric view,
// drawn from their corners in space (x to the right, y towards the
// reader, z up). Parts marked "lift" rise a little when the card around
// them is pointed at.

type P3 = [number, number, number];

const round = (n: number) => Math.round(n * 10) / 10;
const flat = ([x, y, z]: P3) => `${round((x - y) * 0.866)},${round((x + y) * 0.5 - z)}`;
const path = (points: P3[]) => `M${points.map(flat).join("L")}`;
const loop = (points: P3[]) => `${path(points)}Z`;

const FACE = "fill-white stroke-accent";
const FAINT = "fill-none stroke-accent/40";
const LIFT = "transition-transform duration-500 group-hover:-translate-y-2 motion-reduce:transition-none";

/** A box from one corner to the opposite one: its top, left and right sides. */
function Box({ from: [x0, y0, z0], to: [x1, y1, z1], top = FACE }: { from: P3; to: P3; top?: string }) {
  return (
    <>
      <path className={FACE} d={loop([[x0, y1, z0], [x1, y1, z0], [x1, y1, z1], [x0, y1, z1]])} />
      <path className={FACE} d={loop([[x1, y0, z0], [x1, y1, z0], [x1, y1, z1], [x1, y0, z1]])} />
      <path className={top} d={loop([[x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1]])} />
    </>
  );
}

/** A circle lying flat. */
function Disc({ at: [x, y, z], r, className = FACE }: { at: P3; r: number; className?: string }) {
  const points = Array.from({ length: 32 }, (_, i): P3 => [x + r * Math.cos((i * Math.PI) / 16), y + r * Math.sin((i * Math.PI) / 16), z]);
  return <path className={className} d={loop(points)} />;
}

const Line = ({ points, className = FAINT }: { points: P3[]; className?: string }) => <path className={className} d={path(points)} />;

function Art({ children }: { children: ReactNode }) {
  return (
    <svg viewBox="-150 -120 300 240" className="w-[66%] max-w-[340px] overflow-visible" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  );
}

/** A laptop showing the overview. */
function Laptop() {
  const tiles: [number, number, boolean][] = [
    [-58, 62, false],
    [-18, 62, true],
    [22, 62, false],
    [-58, 26, false],
    [-18, 26, false],
    [22, 26, true],
  ];
  return (
    <Art>
      <g transform="translate(0 26)">
      <Line points={[[-70, 60, -30], [70, 60, -30], [70, -40, -30]]} className="fill-none stroke-accent/20" />
      <Box from={[-70, -40, -14]} to={[70, 60, -6]} />
      {[0, 1, 2].map((row) => (
        <Line key={row} points={[[-56, -22 + row * 14, -6], [56, -22 + row * 14, -6]]} />
      ))}
      <path className={FAINT} d={loop([[-20, 26, -6], [20, 26, -6], [20, 50, -6], [-20, 50, -6]])} />
      <Box from={[-70, -46, -6]} to={[70, -40, 84]} />
      <g className={LIFT}>
        {tiles.map(([x, z, on]) => (
          <path key={`${x},${z}`} className={on ? "fill-accent/15 stroke-accent" : "fill-white stroke-accent/50"} d={loop([[x, -40, z - 12], [x + 34, -40, z - 12], [x + 34, -40, z + 14], [x, -40, z + 14]])} />
        ))}
      </g>
      </g>
    </Art>
  );
}

/** Three contact cards, one above the other. */
function Cards() {
  const card = (z: number, top: string) => (
    <>
      <Box from={[-70, -46, z]} to={[70, 46, z + 5]} top={top} />
      <Disc at={[-38, 0, z + 5]} r={18} className={z > 40 ? "fill-accent/15 stroke-accent" : FAINT} />
      <Line points={[[-6, -16, z + 5], [52, -16, z + 5]]} className={z > 40 ? "fill-none stroke-accent" : FAINT} />
      <Line points={[[-6, 2, z + 5], [38, 2, z + 5]]} />
      <Line points={[[-6, 18, z + 5], [46, 18, z + 5]]} />
    </>
  );
  return (
    <Art>
      {card(-48, FACE)}
      {card(-4, FACE)}
      <g className={LIFT}>{card(44, FACE)}</g>
    </Art>
  );
}

/** Three steps down towards the reader: a case answered, waiting and opened. */
function Steps() {
  return (
    <Art>
      <Line points={[[-96, 46, -54], [96, 46, -54], [96, -36, -54]]} className="fill-none stroke-accent/20" />
      <Box from={[-96, -36, -40]} to={[-32, 36, 44]} />
      <Box from={[-32, -36, -40]} to={[32, 36, 8]} />
      <Disc at={[0, 0, 8]} r={16} className={FAINT} />
      <Line points={[[0, -10, 8], [0, 0, 8], [8, 0, 8]]} className="fill-none stroke-accent/60" />
      <Box from={[32, -36, -40]} to={[96, 36, -24]} />
      <Disc at={[64, 0, -24]} r={16} className={FAINT} />
      <g className={LIFT}>
        <Disc at={[-64, 0, 46]} r={20} className="fill-accent/15 stroke-accent" />
        <Line points={[[-69, 5, 46], [-60, 6, 46], [-64, -12, 46]]} className="fill-none stroke-accent" />
      </g>
    </Art>
  );
}

/** An envelope, and the letter above it. */
function Envelope() {
  return (
    <Art>
      <Line points={[[-80, 54, -46], [80, 54, -46], [80, -54, -46]]} className="fill-none stroke-accent/20" />
      <Box from={[-80, -54, -32]} to={[80, 54, -22]} />
      <Line points={[[-80, -54, -22], [0, 8, -22], [80, -54, -22]]} className="fill-none stroke-accent" />
      <Line points={[[-80, 54, -22], [-22, -4, -22]]} />
      <Line points={[[80, 54, -22], [22, -4, -22]]} />
      <g className={LIFT}>
        <Box from={[-54, -40, 34]} to={[54, 40, 37]} />
        <Line points={[[-38, -22, 37], [8, -22, 37]]} className="fill-none stroke-accent" />
        <Line points={[[-38, -6, 37], [38, -6, 37]]} />
        <Line points={[[-38, 8, 37], [38, 8, 37]]} />
        <path className="fill-accent/15 stroke-accent" d={loop([[-38, 18, 37], [-8, 18, 37], [-8, 30, 37], [-38, 30, 37]])} />
      </g>
    </Art>
  );
}

/** A safe with a dial on its door, and a card of details above it. */
function Vault() {
  const front = 40;
  // A circle on the door, which faces the reader.
  const ring = (x: number, z: number, r: number) =>
    loop(Array.from({ length: 32 }, (_, i): P3 => [x + r * Math.cos((i * Math.PI) / 16), front, z + r * Math.sin((i * Math.PI) / 16)]));
  return (
    <Art>
      <Line points={[[-66, 50, -58], [66, 50, -58], [66, -50, -58]]} className="fill-none stroke-accent/20" />
      <Box from={[-56, -40, -44]} to={[56, front, 30]} />
      <path className={FAINT} d={loop([[-44, front, -34], [44, front, -34], [44, front, 20], [-44, front, 20]])} />
      <path className="fill-accent/15 stroke-accent" d={ring(0, -7, 15)} />
      <Line points={[[0, front, -7], [0, front, 4]]} className="fill-none stroke-accent" />
      <g className={LIFT}>
        <Box from={[-36, -26, 50]} to={[36, 26, 53]} />
        <Disc at={[-18, 0, 53]} r={10} className="fill-accent/15 stroke-accent" />
        <Line points={[[0, -10, 53], [24, -10, 53]]} className="fill-none stroke-accent" />
        <Line points={[[0, 2, 53], [20, 2, 53]]} />
        <Line points={[[0, 13, 53], [22, 13, 53]]} />
      </g>
    </Art>
  );
}

export const ART = { laptop: Laptop, cards: Cards, steps: Steps, envelope: Envelope, vault: Vault };
