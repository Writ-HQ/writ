"use client";

import { useSyncExternalStore } from "react";

import { keptInvitation } from "@/lib/workspace/invitation";

const noSubscription = () => () => {};

/**
 * The token of the invitation opened in this tab, which lets its invitee
 * create an account while sign-up is closed (decision 0069); null without
 * one, undefined while rendering on the server.
 */
export function useInvitation(): string | null | undefined {
  return useSyncExternalStore<string | null | undefined>(noSubscription, keptHere, () => undefined);
}

const keptHere = () => keptInvitation();
