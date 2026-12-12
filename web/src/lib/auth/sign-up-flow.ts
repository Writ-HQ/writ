import { hasLocale } from "next-intl";

import { routing } from "../../i18n/routing";
import type { ApiFailure, ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import type { PasswordRules } from "./reset-flow";
import { TERMS_VERSION } from "../../components/auth/terms-docs";
import { invitationOf, signInView, type SignInFlowDeps } from "./sign-in-flow";
import { errorFor, validAuthRequest, type SignInError, type SignInView } from "./sign-in-steps";

// Creating an account on Writ's own pages (decision 0069, phase 4), apart
// from Next.js so that it can be tested: name and email, the emailed code,
// then a password, after which the sign-in goes on as any other. The API
// decides everything. Never logs what was typed.

type SignUpStarted = components["schemas"]["SignUpStarted"];
type SignUpVerified = components["schemas"]["SignUpVerified"];
type SignInStep = components["schemas"]["SignInStep"];

/** Why a step was refused, as the page words it. */
export type SignUpError =
  | Extract<SignInError, "wrong_code" | "expired" | "limited" | "invalid" | "unavailable" | "not_set_up" | "terms">
  | "mismatch"
  | "not_accepted"
  /** Zitadel's "Register allowed" is off. */
  | "closed";

export type SignUpView = {
  step: "details" | "code" | "password" | "signed_up";
  /** With password: what it must have. */
  rules?: PasswordRules;
  /** With signed_up: the account exists, and the sign-in goes on from here. */
  next?: SignInView;
  error?: SignUpError;
};

export type SignUpDeps = Omit<SignInFlowDeps, "call" | "callSetup" | "callProvider"> & {
  call: <T>(operation: "sign-up" | "sign-up/code" | "sign-up/password", body: Record<string, unknown>) => Promise<ApiResult<T>>;
};

const field = (form: FormData, name: string): string => {
  const value = form.get(name);
  return typeof value === "string" ? value : "";
};

export async function runSignUpStep(deps: SignUpDeps, prev: SignUpView, form: FormData): Promise<SignUpView> {
  const intent = field(form, "intent");
  if (intent === "restart") {
    deps.clearState();
    return { step: "details" };
  }
  if (intent === "start") {
    const authRequest = field(form, "authRequest");
    if (!validAuthRequest(authRequest)) return { step: "details", error: "expired" };
    const [email, givenName, familyName] = ["email", "givenName", "familyName"].map((name) => field(form, name).trim()) as [string, string, string];
    if (!email || email.length > 200 || !givenName || givenName.length > 100 || !familyName || familyName.length > 100) {
      return { ...prev, error: "invalid" };
    }
    // The terms the person agreed to in the window, which must be the
    // pages as they are now (decision 0074).
    if (field(form, "terms") !== TERMS_VERSION) return { ...prev, error: "terms" };
    const locale = field(form, "locale");
    const result = await deps.call<SignUpStarted>("sign-up", {
      auth_request_id: authRequest,
      email,
      given_name: givenName,
      family_name: familyName,
      language: hasLocale(routing.locales, locale) ? locale : routing.defaultLocale,
      terms_version: TERMS_VERSION,
      ...invitationOf(form),
    });
    if (!result.ok) return refused(deps, prev, result);
    deps.saveState(result.data.state);
    return { step: "code" };
  }

  const state = deps.state();
  if (!state) return { step: "details", error: "expired" };
  if (intent === "code") {
    const code = field(form, "code").replace(/\s/g, "");
    if (!/^[0-9]{6}$/.test(code)) return { ...prev, error: "wrong_code" };
    const result = await deps.call<SignUpVerified>("sign-up/code", { state, code });
    if (!result.ok) return refused(deps, prev, result);
    deps.saveState(result.data.state);
    return { step: "password", rules: result.data.password_rules };
  }
  if (intent === "password") {
    const password = field(form, "password");
    if (!password || password.length > 200) return { ...prev, error: "invalid" };
    if (password !== field(form, "again")) return { ...prev, error: "mismatch" };
    const result = await deps.call<SignInStep>("sign-up/password", { state, password });
    if (!result.ok) return refused(deps, prev, result);
    return { step: "signed_up", next: signInView(deps, result.data) };
  }
  return { ...prev, error: "invalid" };
}

/** The view for a refusal: an expired sign-up starts again. */
function refused(deps: SignUpDeps, prev: SignUpView, failure: ApiFailure): SignUpView {
  const error = reason(failure);
  if (error !== "expired" && error !== "closed") return { ...prev, error };
  deps.clearState();
  return { step: "details", error };
}

function reason(failure: ApiFailure): SignUpError {
  if (failure.code === "password_not_accepted") return "not_accepted";
  if (failure.code === "sign_up_closed") return "closed";
  const error = errorFor(failure);
  return error === "failed" || error === "locked" || error === "provider_failed" || error === "account_exists" ? "unavailable" : error;
}
