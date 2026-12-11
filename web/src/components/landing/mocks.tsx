import { ProfilesAvatar } from "@winkfold/avatars/profiles";
import type { ReactNode } from "react";

// Product mock-ups that stand in for screenshots until the real dashboard
// exists. Every name, place and number in them is fictional. They are
// pictures: hidden from screen readers, which get a single description
// from the section that contains them.

// Each person has a face from Winkfold's illustrated "profiles" set, fixed
// so it never changes between renders, on a soft colour of their own.
export const people = {
  marie: { name: "Marie Gagnon", face: "profiles/flower-bob", tint: "#c7d9b0" },
  owen: { name: "Owen Clarke", face: "profiles/combed-side-part", tint: "#d8c6e8" },
  priya: { name: "Priya Nair", face: "profiles/scalloped-bob", tint: "#f3d3b8" },
  dev: { name: "Dev Sharma", face: "profiles/round-frames", tint: "#bcd7ec" },
  sam: { name: "Sam Taylor", face: "profiles/golden-quiff", tint: "#e7e0a9" },
  jordan: { name: "Jordan Lee", face: "profiles/chestnut-fringe", tint: "#c9e3dc" },
} as const;

export type Person = (typeof people)[keyof typeof people];

// A person's face, sized by the classes in `size` (height and width). Still,
// with no title: the pictures it sits in are hidden from screen readers.
export function Avatar({ person, size = "h-6 w-6" }: { person: Person; size?: string }) {
  return (
    <span className={`inline-flex shrink-0 overflow-hidden rounded-full ${size}`}>
      <ProfilesAvatar name={person.name} avatar={person.face} background={person.tint} size="100%" shape="circle" motion="off" title={false} aria-hidden="true" />
    </span>
  );
}

export function Card({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    // The reference's frame: a 6px corner and a three-layer shadow.
    <div
      className={`rounded-[6px] bg-white shadow-[0_-5.4px_9.7px_0_rgb(0_0_0/0.03),0_8.6px_19.3px_-6.4px_rgb(24_39_75/0.12),0_12.9px_45px_-4.3px_rgb(24_39_75/0.12)] ${className}`}
    >
      {children}
    </div>
  );
}
