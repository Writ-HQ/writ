"use server";

import { cookies, headers } from "next/headers";

import { readAuthConfig } from "@/lib/auth/config";
import { callSignIn, stepCookie, type SignInSetup } from "@/lib/auth/own-sign-in";
import { runSignInStep } from "@/lib/auth/sign-in-flow";
import { visitorAddress, type SignInView } from "@/lib/auth/sign-in-steps";

/**
 * One step of Writ's own sign-in (decision 0069): runSignInStep with the
 * step cookie and the API. Never logs what was typed.
 */
export async function signInStep(prev: SignInView, form: FormData): Promise<SignInView> {
  const config = readAuthConfig();
  if (!config.ok) return { step: "email", error: "not_set_up" };
  const cookie = stepCookie(config.config.secure);
  const jar = await cookies();
  const address = visitorAddress(await headers());
  return runSignInStep(
    {
      call: (operation, body) => callSignIn(operation, body, address),
      callSetup: (body) => callSignIn<SignInSetup>("setup", body, address),
      state: () => jar.get(cookie.name)?.value,
      saveState: (state) => jar.set(cookie.name, state, cookie.options),
      clearState: () => jar.delete(cookie.name),
      appUrl: config.config.appUrl,
    },
    prev,
    form,
  );
}
