import { hasLocale } from "next-intl";

import { routing } from "../../i18n/routing";
import type { ApiFailure, ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import { errorFor, type SignInError } from "./sign-in-steps";

// A forgotten password (decision 0069, phase 3), apart from Next.js so
// that it can be tested: asking for the emailed link, and choosing a new
// password with it. The API decides everything. Never logs what was typed
// or the link's token.

export type PasswordRules = components["schemas"]["PasswordRules"];

/** Why a step was refused, as the page words it. */
export type ResetError = Extract<SignInError, "limited" | "invalid" | "unavailable" | "not_set_up"> | "mismatch" | "not_accepted";

export type ForgotView = { step: "ask" | "sent"; error?: ResetError };

export type ResetView = {
  step: "checking" | "choose" | "expired" | "done";
  /** With choose: what the password must have. */
  rules?: PasswordRules;
  error?: ResetError;
};

export type ResetDeps = {
  call: <T>(operation: "forgot-password" | "reset-password/check" | "reset-password", body: Record<string, unknown>) => Promise<ApiResult<T>>;
};

const field = (form: FormData, name: string): string => {
  const value = form.get(name);
  return typeof value === "string" ? value : "";
};

function language(form: FormData): string {
  const locale = field(form, "locale");
  return hasLocale(routing.locales, locale) ? locale : routing.defaultLocale;
}

export async function runForgotPassword(deps: ResetDeps, form: FormData): Promise<ForgotView> {
  const email = field(form, "email").trim();
  if (!email || email.length > 200) return { step: "ask", error: "invalid" };
  const result = await deps.call("forgot-password", { login_name: email, language: language(form) });
  return result.ok ? { step: "sent" } : { step: "ask", error: reason(result) };
}

/** The link's token: base64url, as the API makes it. */
const TOKEN = /^[A-Za-z0-9_-]{1,2000}$/;

/** The token in a reset link's fragment, or "" if there is none. */
export function resetToken(hash: string): string {
  const token = hash.replace(/^#/, "");
  return TOKEN.test(token) ? token : "";
}

export async function runResetPassword(deps: ResetDeps, prev: ResetView, form: FormData): Promise<ResetView> {
  const token = resetToken(field(form, "token"));
  if (!token) return { step: "expired" };
  if (field(form, "intent") === "check") {
    const result = await deps.call<PasswordRules>("reset-password/check", { token });
    return result.ok ? { step: "choose", rules: result.data } : refused({ step: "checking" }, result);
  }
  const password = field(form, "password");
  if (!password || password.length > 200) return { ...prev, error: "invalid" };
  if (password !== field(form, "again")) return { ...prev, error: "mismatch" };
  const result = await deps.call("reset-password", { token, password, language: language(form) });
  return result.ok ? { step: "done" } : refused(prev, result);
}

function refused(prev: ResetView, failure: ApiFailure): ResetView {
  if (failure.code === "sign_in_expired") return { step: "expired" };
  return { ...prev, error: reason(failure) };
}

function reason(failure: ApiFailure): ResetError {
  if (failure.code === "password_not_accepted") return "not_accepted";
  const error = errorFor(failure);
  return error === "limited" || error === "invalid" || error === "not_set_up" ? error : "unavailable";
}
