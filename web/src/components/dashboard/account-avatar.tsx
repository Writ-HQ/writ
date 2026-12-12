"use client";

import { ProfilesAvatar } from "@winkfold/avatars/profiles";
import dynamic from "next/dynamic";
import type { ComponentType } from "react";

import type { Account, Face } from "./account";
import { packOf } from "./avatars";

type PackProps = {
  name: string;
  avatar: string;
  background?: string;
  size: string;
  shape: "circle";
  motion: "off";
  title: false;
  "aria-hidden": "true";
};

// Every default face is in the profiles pack, which is always loaded. A
// face chosen from another pack (decision 0073) loads that pack only.
const PACKS: Record<string, ComponentType<PackProps>> = {
  profiles: ProfilesAvatar as ComponentType<PackProps>,
  doodles: dynamic(() => import("@winkfold/avatars/doodles").then((m) => m.DoodlesAvatar as ComponentType<PackProps>)),
  blocks: dynamic(() => import("@winkfold/avatars/blocks").then((m) => m.BlocksAvatar as ComponentType<PackProps>)),
  bloom: dynamic(() => import("@winkfold/avatars/bloom").then((m) => m.BloomAvatar as ComponentType<PackProps>)),
  stamps: dynamic(() => import("@winkfold/avatars/stamps").then((m) => m.StampsAvatar as ComponentType<PackProps>)),
  pixels: dynamic(() => import("@winkfold/avatars/pixels").then((m) => m.PixelsAvatar as ComponentType<PackProps>)),
};

/** A face, sized by the classes in `className` (height and width). Decorative. */
export function FaceAvatar({ face, name, className = "size-7" }: { face: Face; name: string; className?: string }) {
  const Pack = PACKS[packOf(face.avatar)] ?? ProfilesAvatar;
  return (
    <span className={`inline-flex shrink-0 overflow-hidden rounded-full ${className}`}>
      <Pack name={name} avatar={face.avatar} background={face.tint} size="100%" shape="circle" motion="off" title={false} aria-hidden="true" />
    </span>
  );
}

// The signed-in person's face. Decorative: their name is always written
// beside it.
export function AccountAvatar({ account, className = "size-7" }: { account: Account; className?: string }) {
  return <FaceAvatar face={account.face} name={account.name || account.email} className={className} />;
}
