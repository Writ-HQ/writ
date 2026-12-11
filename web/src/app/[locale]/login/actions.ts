"use server";

import { cookies, headers } from "next/headers";

import { readAuthConfig } from "@/lib/auth/config";
import { callSignIn, SIGN_UP_STEP_SECONDS, stepCookie, type SignInProviderStarted, type SignInSetup } from "@/lib/auth/own-sign-in";
import { runSignInStep } from "@/lib/auth/sign-in-flow";
import { visitorAddress, type SignInView } from "@/lib/auth/sign-in-steps";
import { runSignUpStep, type SignUpView } from "@/lib/auth/sign-up-flow";

/**
 * One step of Writ's own sign-in (decision 0069): runSignInStep with the
 * step cookie and the API. Never logs what was typed.
 */
export async function signInStep(prev: SignInView, form: FormData): Promise<SignInView> {
  const config = readAuthConfig();
  if (!config.ok) return { step: "email", error: "not_set_up" };
  // As long as the longest state: someone new who came from a provider
  // waits for an email. The API's states run out on their own.
  const cookie = stepCookie(config.config.secure, SIGN_UP_STEP_SECONDS);
  const jar = await cookies();
  const address = visitorAddress(await headers());
  return runSignInStep(
    {
      call: (operation, body) => callSignIn(operation, body, address),
      callSetup: (body) => callSignIn<SignInSetup>("setup", body, address),
      callProvider: (body) => callSignIn<SignInProviderStarted>("provider", body, address),
      state: () => jar.get(cookie.name)?.value,
      saveState: (state) => jar.set(cookie.name, state, cookie.options),
      clearState: () => jar.delete(cookie.name),
      appUrl: config.config.appUrl,
    },
    prev,
    form,
  );
}

/**
 * One step of creating an account (phase 4), kept in the same cookie.
 * Never logs what was typed.
 */
export async function signUpStep(prev: SignUpView, form: FormData): Promise<SignUpView> {
  const config = readAuthConfig();
  if (!config.ok) return { step: "details", error: "not_set_up" };
  const cookie = stepCookie(config.config.secure, SIGN_UP_STEP_SECONDS);
  const jar = await cookies();
  const address = visitorAddress(await headers());
  return runSignUpStep(
    {
      call: (operation, body) => callSignIn(operation, body, address),
      state: () => jar.get(cookie.name)?.value,
      saveState: (state) => jar.set(cookie.name, state, cookie.options),
      clearState: () => jar.delete(cookie.name),
      appUrl: config.config.appUrl,
    },
    prev,
    form,
  );
}
