"use server";

import { headers } from "next/headers";

import { callSignIn } from "@/lib/auth/own-sign-in";
import { runForgotPassword, runResetPassword, type ForgotView, type ResetDeps, type ResetView } from "@/lib/auth/reset-flow";
import { visitorAddress } from "@/lib/auth/sign-in-steps";

async function deps(): Promise<ResetDeps> {
  const address = visitorAddress(await headers());
  return { call: <T,>(operation: Parameters<ResetDeps["call"]>[0], body: Record<string, unknown>) => callSignIn<T>(operation, body, address) };
}

/** Asks for the link. Never logs what was typed. */
export async function askForReset(_prev: ForgotView, form: FormData): Promise<ForgotView> {
  return runForgotPassword(await deps(), form);
}

/** Checks the link, or sets the password with it. */
export async function resetPassword(prev: ResetView, form: FormData): Promise<ResetView> {
  return runResetPassword(await deps(), prev, form);
}
