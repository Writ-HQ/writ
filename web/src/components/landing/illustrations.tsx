"use client";

import { useFormatter, useTranslations } from "next-intl";
import { useLayoutEffect, useRef, useState, type CSSProperties } from "react";

import {
  BriefcaseSolid,
  Check,
  ClipboardSolid,
  ListSolid,
  LockSolid,
  UsersSolid,
} from "@/components/ui/icons";
import { useReducedMotion } from "@/lib/motion";

import { useTick } from "./live-mocks";
import { people } from "./mocks";

// Pictures for the features that are not shown as app screens (Contacts
// and the social inbox are): each tells its feature's idea with a small
// animation of its own instead. A case travels its path to closed; an
// email goes out to people, passing over those who have not agreed; a
// volunteer reaches only the lists they are given; consent prints onto a
// ledger that is never rewritten. They move only while on screen, and
// show their finished state to people who ask for less motion. Every name
// is fictional.

// ---- Casework: the path a case takes ----

/** The path a case travels, in a 600 x 500 picture, and where its stops fall along it. */
const JOURNEY_PATH =
  "M 70 420 C 170 420, 170 320, 260 305 S 390 220, 440 190 S 545 110, 545 78";
const STOPS = [0, 0.34, 0.67, 1];

export function CaseJourney() {
  const t = useTranslations("Landing.mock.journey");
  const c = useTranslations("Landing.mock.casePanel");
  const reduce = useReducedMotion();
  const [ref, tick] = useTick(2400);
  const pathRef = useRef<SVGPathElement>(null);
  const [points, setPoints] = useState<{ x: number; y: number }[]>([]);
  // Measured once in the browser: where each stop falls on the curve.
  useLayoutEffect(() => {
    const path = pathRef.current;
    if (!path) return;
    const length = path.getTotalLength();
    setPoints(
      STOPS.map((f) => {
        const p = path.getPointAtLength(f * length);
        return { x: p.x, y: p.y };
      }),
    );
  }, []);

  // Four stops, then a pause at the last before it starts again.
  const phase = tick % (STOPS.length + 1);
  const at = reduce ? STOPS.length - 1 : Math.min(phase, STOPS.length - 1);
  const labels = [
    t("opened"),
    t("assigned", { name: people.jordan.name }),
    c("waitingOn"),
    t("closed"),
  ];
  const here = points[at];
  const moving = !reduce && at > 0;

  return (
    <div ref={ref} className="absolute inset-0 text-ink">
      {/* The case itself. */}
      <div className="absolute top-[7%] left-[6%] z-10 w-[min(62%,300px)] rounded-[22px] bg-white p-4 shadow-[0_10px_40px_-10px_rgb(24_39_75/0.2)]">
        <p className="text-[12.5px] text-muted">
          {c("number", { number: 128 })}
        </p>
        <p className="mt-1 text-[19px] leading-6 tracking-[-0.02em]">
          {c("s1")}
        </p>
        <p className="mt-2 flex items-center gap-2 text-[13px] text-ink/70">
          <span
            className={`inline-flex size-5 items-center justify-center rounded-full text-[8px] font-semibold ${people.marie.tint}`}
          >
            {people.marie.initials}
          </span>
          {people.marie.name}
        </p>
      </div>

      <svg
        viewBox="0 0 600 500"
        preserveAspectRatio="xMidYMid meet"
        className="absolute inset-0 h-full w-full"
        aria-hidden="true"
      >
        {/* The road ahead, and the part travelled. */}
        <path
          ref={pathRef}
          d={JOURNEY_PATH}
          fill="none"
          stroke="white"
          strokeOpacity="0.85"
          strokeWidth="4"
          strokeLinecap="round"
          strokeDasharray="1 12"
        />
        <path
          d={JOURNEY_PATH}
          fill="none"
          stroke="currentColor"
          strokeWidth="4"
          strokeLinecap="round"
          pathLength={1}
          strokeDasharray="1"
          strokeDashoffset={1 - STOPS[at]!}
          style={{
            transition: moving
              ? "stroke-dashoffset 1.1s cubic-bezier(0.65, 0, 0.35, 1)"
              : "none",
          }}
        />
        {points.map((p, i) => {
          const reached = i <= at;
          const right = i < 2;
          return (
            <g key={i}>
              <circle
                cx={p.x}
                cy={p.y}
                r="13"
                fill={reached ? "currentColor" : "white"}
                stroke="currentColor"
                strokeOpacity={reached ? 1 : 0.15}
                strokeWidth="2"
                style={{ transition: "fill 400ms" }}
              />
              {reached && (
                <path
                  d={`M ${p.x - 5} ${p.y} l 3.5 3.5 l 6.5 -7`}
                  fill="none"
                  stroke="white"
                  strokeWidth="2.4"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              )}
              <text
                x={right ? p.x + 24 : p.x - 24}
                y={p.y + 5}
                textAnchor={right ? "start" : "end"}
                fontSize="17"
                fill="currentColor"
                fillOpacity={reached ? 0.9 : 0.4}
                style={{
                  transition: "fill-opacity 400ms",
                  letterSpacing: "-0.01em",
                }}
              >
                {labels[i]}
              </text>
            </g>
          );
        })}
        {/* Where the case is now. */}
        {here && (
          <g
            style={{
              transform: `translate(${here.x}px, ${here.y}px)`,
              transition: moving
                ? "transform 1.1s cubic-bezier(0.65, 0, 0.35, 1)"
                : "none",
            }}
          >
            <circle r="26" fill="currentColor" fillOpacity="0.1">
              {!reduce && (
                <animate
                  attributeName="r"
                  values="18;30;18"
                  dur="2s"
                  repeatCount="indefinite"
                />
              )}
            </circle>
          </g>
        )}
      </svg>

      {/* How long it has been open. */}
      <p
        key={`d-${at}`}
        className="live-fade absolute right-[6%] bottom-[7%] rounded-full bg-white px-3.5 py-1.5 text-[14px] shadow-[0_8px_24px_-10px_rgb(24_39_75/0.3)]"
      >
        {at === STOPS.length - 1
          ? t("closedIn", { count: 9 })
          : t("daysOpen", { count: [0, 1, 4][at]! })}
      </p>
    </div>
  );
}

// ---- Email: a mailing going out ----

/** Who the email goes to, around it; those marked `skip` have not agreed to email. */
const RECIPIENTS = [
  { person: people.marie, x: 20, y: 22 },
  { person: people.owen, x: 50, y: 12 },
  { person: people.priya, x: 80, y: 22, skip: true },
  { person: people.dev, x: 88, y: 52 },
  { person: people.sam, x: 78, y: 80 },
  {
    person: { initials: "AR", tint: "bg-[#f2c9d4]" },
    x: 48,
    y: 88,
    skip: true,
  },
  { person: people.jordan, x: 19, y: 80 },
  { person: { initials: "LB", tint: "bg-[#d6d0f0]" }, x: 11, y: 51 },
] as const;

export function EmailBurst() {
  const t = useTranslations("Landing.mock");
  const e = useTranslations("Landing.mock.emailPanel");
  const format = useFormatter();
  const reduce = useReducedMotion();
  const [ref, tick] = useTick(1100);
  const n = RECIPIENTS.length;
  // One person each step, all of them, then a pause before it starts again.
  const step = reduce ? n : tick % (n + 2);
  const target = step < n ? RECIPIENTS[step] : null;
  const done = RECIPIENTS.slice(0, Math.min(step + 1, n));
  const sent = 1168 + done.filter((r) => !("skip" in r)).length;
  const skipped = 41 + done.filter((r) => "skip" in r).length;

  return (
    <div ref={ref} className="absolute inset-0 text-ink">
      {/* The email, in the middle. */}
      <div className="absolute top-1/2 left-1/2 z-10 flex -translate-x-1/2 -translate-y-1/2 flex-col items-center">
        <svg
          viewBox="0 0 120 84"
          className="w-[clamp(96px,22%,140px)] drop-shadow-[0_14px_24px_rgb(24_39_75/0.18)]"
          aria-hidden="true"
        >
          <rect x="2" y="2" width="116" height="80" rx="12" fill="white" />
          <path
            d="M6 10 L60 48 L114 10"
            fill="none"
            stroke="currentColor"
            strokeOpacity="0.2"
            strokeWidth="3"
            strokeLinejoin="round"
          />
        </svg>
        <p className="mt-3 rounded-full bg-white/80 px-3 py-1 text-[13px] whitespace-nowrap backdrop-blur">
          {t("subjectValue")}
        </p>
      </div>

      {/* A letter on its way. */}
      {target && !("skip" in target) && (
        <div
          key={`fly-${tick}`}
          className="email-fly pointer-events-none absolute inset-0"
          style={
            { "--tx": `${target.x}%`, "--ty": `${target.y}%` } as CSSProperties
          }
        >
          <span className="absolute top-0 left-0 flex size-7 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-lg bg-white shadow-md">
            <svg viewBox="0 0 16 12" className="w-3.5" aria-hidden="true">
              <rect
                x="0.75"
                y="0.75"
                width="14.5"
                height="10.5"
                rx="2"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.3"
              />
              <path
                d="M1.5 1.5 L8 6.5 L14.5 1.5"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.3"
              />
            </svg>
          </span>
        </div>
      )}

      {/* The people it goes to. */}
      {RECIPIENTS.map((r, i) => {
        const reached = i < done.length;
        const skip = "skip" in r;
        const justNow = target === r;
        return (
          <div
            key={i}
            className="absolute -translate-x-1/2 -translate-y-1/2"
            style={{ left: `${r.x}%`, top: `${r.y}%` }}
          >
            <span
              className={`relative flex size-11 items-center justify-center rounded-full text-[12px] font-semibold text-ink/70 ring-2 transition-all duration-500 ${r.person.tint} ${
                reached
                  ? skip
                    ? "opacity-40 ring-white/0 grayscale"
                    : "ring-positive"
                  : "ring-white"
              }`}
            >
              {r.person.initials}
              {reached && !skip && (
                <span className="absolute -right-1 -bottom-1 flex size-5 items-center justify-center rounded-full bg-positive text-white ring-2 ring-white">
                  <Check strokeWidth={3} className="size-3" />
                </span>
              )}
            </span>
            {skip && justNow && (
              <span className="live-pop absolute top-full left-1/2 mt-2 -translate-x-1/2 rounded-full bg-white px-2.5 py-1 text-[12px] whitespace-nowrap text-ink/70 shadow">
                {e("skipped")}
              </span>
            )}
          </div>
        );
      })}

      {/* The counts. */}
      <dl className="absolute top-[5%] right-[4%] flex gap-4 rounded-2xl bg-white/85 px-4 py-2.5 text-[13px] backdrop-blur">
        <div>
          <dt className="text-muted">{e("sentTo")}</dt>
          <dd
            key={`s-${sent}`}
            className="live-fade text-[18px] font-medium tabular-nums"
          >
            {format.number(sent)}
          </dd>
        </div>
        <div>
          <dt className="text-muted">{e("skippedOne")}</dt>
          <dd
            key={`k-${skipped}`}
            className="live-fade text-[18px] font-medium tabular-nums"
          >
            {format.number(skipped)}
          </dd>
        </div>
      </dl>
    </div>
  );
}

// ---- Volunteers: who can reach what ----

type Reach = {
  key: string;
  label: string;
  icon: typeof ListSolid;
  y: number;
  volunteer: boolean;
  staff: boolean;
};

export function AccessMap() {
  const t = useTranslations("Landing.mock");
  const a = useTranslations("Landing.mock.access");
  const m = useTranslations("Landing.mock.accessMap");
  const reduce = useReducedMotion();
  const [ref, tick] = useTick(3000);
  const staff = !reduce && tick % 2 === 1;
  const items: Reach[] = [
    {
      key: "canvass",
      label: a("canvass"),
      icon: ListSolid,
      y: 14,
      volunteer: true,
      staff: true,
    },
    {
      key: "phone",
      label: a("phoneBank"),
      icon: ListSolid,
      y: 32,
      volunteer: true,
      staff: true,
    },
    {
      key: "all",
      label: a("allLists"),
      icon: UsersSolid,
      y: 50,
      volunteer: false,
      staff: true,
    },
    {
      key: "cases",
      label: m("casework"),
      icon: BriefcaseSolid,
      y: 68,
      volunteer: false,
      staff: true,
    },
    {
      key: "exports",
      label: a("exports"),
      icon: ClipboardSolid,
      y: 86,
      volunteer: false,
      staff: false,
    },
  ];
  const FROM = { x: 24, y: 50 };
  const TO_X = 56;

  return (
    <div ref={ref} className="absolute inset-0 text-ink">
      {/* The lines from the person to what they can and cannot reach. */}
      <svg
        viewBox="0 0 100 100"
        preserveAspectRatio="none"
        className="absolute inset-0 h-full w-full"
        aria-hidden="true"
      >
        {items.map((it) => {
          const open = staff ? it.staff : it.volunteer;
          const d = `M ${FROM.x} ${FROM.y} C ${FROM.x + 16} ${FROM.y}, ${TO_X - 16} ${it.y}, ${TO_X} ${it.y}`;
          return (
            <path
              key={it.key}
              d={d}
              fill="none"
              stroke="currentColor"
              strokeOpacity={open ? 0.75 : 0.18}
              strokeWidth={open ? 2 : 1.5}
              strokeDasharray={open ? "6 6" : "2 6"}
              vectorEffect="non-scaling-stroke"
              className={open && !reduce ? "access-flow" : ""}
              style={{ transition: "stroke-opacity 500ms" }}
            />
          );
        })}
      </svg>

      {/* The person, and their role. */}
      {/* The avatar sits where the lines start; the name and role hang below it. */}
      <div
        className="absolute -translate-x-1/2 -translate-y-1/2"
        style={{ left: `${FROM.x}%`, top: `${FROM.y}%` }}
      >
        <span
          className={`flex size-16 items-center justify-center rounded-full text-[18px] font-semibold text-ink/70 ring-4 ring-white ${people.marie.tint}`}
        >
          {people.marie.initials}
        </span>
        <div className="absolute top-full left-1/2 flex -translate-x-1/2 flex-col items-center">
          <span className="mt-2.5 text-[14px] whitespace-nowrap">
            {people.marie.name}
          </span>
          <span className="relative mt-2 flex rounded-full bg-white/80 p-1 text-[12.5px] backdrop-blur">
            <span
              aria-hidden="true"
              className="absolute inset-y-1 w-[calc(50%-4px)] rounded-full bg-ink transition-transform duration-500 ease-[cubic-bezier(0.65,0,0.35,1)]"
              style={{
                transform: staff ? "translateX(100%)" : "translateX(0)",
              }}
            />
            <span
              className={`relative z-10 w-20 py-1 text-center transition-colors duration-500 ${staff ? "text-ink/60" : "text-white"}`}
            >
              {t("roles.volunteer")}
            </span>
            <span
              className={`relative z-10 w-20 py-1 text-center transition-colors duration-500 ${staff ? "text-white" : "text-ink/60"}`}
            >
              {t("roles.staff")}
            </span>
          </span>
        </div>
      </div>

      {/* What there is to reach. */}
      {items.map((it) => {
        const open = staff ? it.staff : it.volunteer;
        const Icon = it.icon;
        return (
          <div
            key={it.key}
            className={`absolute flex w-[min(40%,230px)] -translate-y-1/2 items-center gap-2.5 rounded-2xl px-3 py-2.5 text-[14px] transition-all duration-500 ${
              open
                ? "bg-white shadow-[0_8px_24px_-12px_rgb(24_39_75/0.35)]"
                : "bg-white/45 text-ink/45"
            }`}
            style={{ left: `${TO_X}%`, top: `${it.y}%` }}
          >
            <Icon className="size-4 shrink-0" />
            <span className="min-w-0 flex-1 truncate">{it.label}</span>
            {open ? (
              <Check
                strokeWidth={2.4}
                className="size-4 shrink-0 text-positive"
              />
            ) : (
              <LockSolid className="size-4 shrink-0" />
            )}
          </div>
        );
      })}
      <p
        key={`n-${staff}`}
        className="live-fade absolute bottom-[4%] left-[6%] max-w-[44%] text-[13px] leading-[18px] text-ink/65"
      >
        {staff ? m("staffSees") : a("nothingElse")}
      </p>
    </div>
  );
}

// ---- Consent: a ledger that is only ever added to ----

type Channel = "email" | "sms" | "phone" | "mail";
const CHANNELS: Channel[] = ["email", "sms", "phone", "mail"];
const START: Record<Channel, boolean> = {
  email: true,
  sms: false,
  phone: true,
  mail: false,
};

export function ConsentLedger() {
  const t = useTranslations("Landing.mock");
  const c = useTranslations("Landing.mock.consentPanel");
  const l = useTranslations("Landing.mock.ledger");
  const [ref, tick] = useTick(2600);

  // Each step, one channel in turn changes; every change is a new line.
  const changes = Array.from(
    { length: tick },
    (_, i) => CHANNELS[i % CHANNELS.length]!,
  );
  const state = { ...START };
  const lines: { id: number; channel: Channel; on: boolean }[] = [
    { id: -3, channel: "mail", on: false },
    { id: -2, channel: "phone", on: true },
    { id: -1, channel: "email", on: true },
  ];
  changes.forEach((ch, i) => {
    state[ch] = !state[ch];
    lines.push({ id: i, channel: ch, on: state[ch] });
  });
  const shown = lines.slice(-4).reverse();
  const label = (ch: Channel) =>
    ch === "mail" ? l("mail") : t(`channels.${ch}`);
  const latest = tick > 0 ? CHANNELS[(tick - 1) % CHANNELS.length] : null;

  return (
    <div ref={ref} className="absolute inset-0 text-ink">
      {/* Where things stand now, channel by channel. */}
      <ul className="absolute top-1/2 left-[6%] w-[38%] -translate-y-1/2 space-y-2.5">
        {CHANNELS.map((ch) => {
          const on = state[ch];
          return (
            <li
              key={ch}
              className={`flex items-center justify-between gap-3 rounded-2xl bg-white px-3.5 py-3 text-[14px] transition-shadow duration-500 ${latest === ch ? "shadow-[0_10px_28px_-12px_rgb(24_39_75/0.45)]" : "shadow-[0_6px_18px_-14px_rgb(24_39_75/0.4)]"}`}
            >
              <span className="min-w-0 truncate">{label(ch)}</span>
              <span
                className={`relative h-6 w-11 shrink-0 rounded-full transition-colors duration-500 ${on ? "bg-positive" : "bg-ink/15"}`}
              >
                <span
                  className={`absolute top-0.5 left-0.5 size-5 rounded-full bg-white shadow transition-transform duration-500 ${on ? "translate-x-5" : ""}`}
                />
              </span>
            </li>
          );
        })}
      </ul>

      {/* The record: a strip of paper, newest line on top. */}
      <div className="absolute top-[8%] right-[6%] w-[46%]">
        <div className="relative z-10 h-4 rounded-full bg-ink/85 shadow-inner" />
        <div className="ledger-paper relative -mt-2 mx-2 bg-white px-4 pt-5 pb-7 shadow-[0_14px_34px_-14px_rgb(24_39_75/0.4)]">
          <p className="text-[11.5px] tracking-[0.08em] text-muted uppercase">
            {c("consent")} · {people.marie.name}
          </p>
          <ul className="mt-3 space-y-2.5 font-mono text-[12.5px] leading-[17px]">
            {shown.map((line, i) => (
              <li
                key={line.id}
                className={`${i === 0 && line.id >= 0 ? "live-in" : "live-shift"} border-b border-dashed border-ink/10 pb-2.5`}
              >
                <span className="flex justify-between gap-2">
                  <span className="truncate">{label(line.channel)}</span>
                  <span className={line.on ? "text-positive" : "text-warning"}>
                    {line.on ? t("optedIn") : t("optedOut")}
                  </span>
                </span>
                <span className="flex justify-between gap-2 text-muted">
                  <span className="truncate">
                    {line.on ? c("sourceForm") : c("sourceUnsubscribe")}
                  </span>
                  <span className="shrink-0">
                    {i === 0 && line.id >= 0
                      ? t("justNow")
                      : l("ago", { count: (i + 1) * 3 })}
                  </span>
                </span>
              </li>
            ))}
          </ul>
          <p className="mt-3 text-[12px] leading-4 text-ink/60">{l("kept")}</p>
        </div>
      </div>
    </div>
  );
}
