import type { ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import { parseCredential } from "./sign-in-flow";
import { errorFor, isSetupMethod, type SetupMethod, type SetupView, type SignInError } from "./sign-in-steps";
import { setupView } from "./setup-view";

// Changing one's own sign-in methods in Settings (decision 0069, phase
// 2b), one's own address on the profile page (decision 0071), and a
// platform admin suspending a workspace (decision 0076) or locking,
// unlocking or closing an account (decision 0077), apart
// from Next.js so that it can be tested. The API decides
// everything: it asks who the person is before any change, and its
// answers come back as sealed states kept in two cookies, one while it is
// asking and one that allows changes for ten minutes. Never logs what was
// typed.

type Schemas = components["schemas"];

/** What the person asked to change. */
export type Wanted =
  | { action: "add"; method: SetupMethod }
  | { action: "remove"; method: SetupMethod | "provider"; id?: string }
  | { action: "email"; email: string; language: "en" | "fr" }
  | { action: "suspend"; workspace: string; reason: string }
  | { action: "unsuspend"; workspace: string; reason: string }
  | { action: "lock"; account: string; reason: string }
  | { action: "unlock"; account: string; reason: string }
  | { action: "close"; account: string; reason: string };

/** What a platform admin may do to an account, and the most each reason may hold. */
const ACCOUNT_REASON = { lock: 200, unlock: 200, close: 500 } as const;

export type MethodsError = SignInError | "last" | "confirm_failed" | "last_owner" | "account_closed" | "conflict";

export type MethodsView = {
  /** idle: the list. The rest are asked in a dialog; email_code is the code sent to a new address. */
  step: "idle" | "password" | "passkey" | "code" | "security_key" | "setup" | "email_code";
  wanted?: Wanted;
  passwordAllowed?: boolean;
  /** With passkey and security_key: the options for navigator.credentials.get. */
  webauthn?: Record<string, unknown>;
  setup?: SetupView;
  error?: MethodsError;
  /** With idle: what was just done. */
  done?: "added" | "removed" | "email_changed" | "suspended" | "unsuspended" | "locked" | "unlocked" | "closed";
};

/** Where a sealed state is kept: while confirming, once confirmed, and while a new address waits for its code. */
export type StateKind = "confirming" | "confirmed" | "email";

export type MethodsDeps = {
  confirm: (body: Schemas["SignInMethodConfirm"]) => Promise<ApiResult<Schemas["SignInStep"]>>;
  add: (body: Schemas["SignInSetupRequest"]) => Promise<ApiResult<Schemas["SignInSetup"]>>;
  finish: (body: Schemas["SignInSetupFinishRequest"]) => Promise<ApiResult<unknown>>;
  remove: (body: Schemas["SignInMethodRemove"]) => Promise<ApiResult<unknown>>;
  startEmail: (body: Schemas["EmailChangeRequest"]) => Promise<ApiResult<Schemas["EmailChangeStarted"]>>;
  finishEmail: (body: Schemas["EmailChangeFinish"]) => Promise<ApiResult<unknown>>;
  suspend: (workspace: string, suspended: boolean, body: Schemas["WorkspaceSuspension"]) => Promise<ApiResult<unknown>>;
  account: (account: string, action: "lock" | "unlock" | "close", body: Schemas["AdminAccountAction"]) => Promise<ApiResult<unknown>>;
  state: (kind: StateKind) => string | undefined;
  saveState: (kind: StateKind, state: string) => void;
  clearState: (kind: StateKind) => void;
};

export async function runMethodsStep(deps: MethodsDeps, prev: MethodsView, form: FormData): Promise<MethodsView> {
  const intent = String(form.get("intent") ?? "");
  if (intent === "want") {
    const wanted = readWanted(form);
    return wanted ? change(deps, wanted) : { step: "idle", error: "invalid" };
  }
  if (intent === "setup_finish") return finish(deps, prev, form);
  if (intent === "email_code") return finishEmail(deps, prev, form);

  // An answer to the confirmation.
  const state = deps.state("confirming");
  if (!state) return { step: "idle", error: "expired" };
  let body: Schemas["SignInMethodConfirm"];
  switch (intent) {
    case "password":
      body = { state, password: String(form.get("password") ?? "") };
      break;
    case "code":
      body = { state, code: digits(form) };
      break;
    case "passkey": {
      const credential = parseCredential(form.get("credential"));
      if (!credential) return { ...prev, error: "confirm_failed" };
      body = { state, credential };
      break;
    }
    default:
      return { ...prev, error: "invalid" };
  }
  return confirm(deps, body, prev.wanted, prev);
}

const digits = (form: FormData) => String(form.get("code") ?? "").replace(/\s/g, "");

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function readWanted(form: FormData): Wanted | undefined {
  const action = form.get("action");
  if (action === "suspend" || action === "unsuspend") {
    const workspace = String(form.get("workspace") ?? "");
    const reason = String(form.get("reason") ?? "").trim();
    return UUID.test(workspace) && reason && [...reason].length <= 500 ? { action, workspace, reason } : undefined;
  }
  if (action === "lock" || action === "unlock" || action === "close") {
    const account = String(form.get("account") ?? "");
    const reason = String(form.get("reason") ?? "").trim();
    return UUID.test(account) && reason && [...reason].length <= ACCOUNT_REASON[action] ? { action, account, reason } : undefined;
  }
  const method = form.get("method");
  const id = form.get("id");
  if (action === "email") {
    const email = String(form.get("email") ?? "").trim();
    const language = form.get("locale") === "fr" ? "fr" : "en";
    return email && email.length <= 200 ? { action, email, language } : undefined;
  }
  if (action === "add") return isSetupMethod(method) ? { action, method } : undefined;
  if (action !== "remove" || (!isSetupMethod(method) && method !== "provider")) return undefined;
  return { action, method, ...(typeof id === "string" && id ? { id } : {}) };
}

/** Makes the change, or asks who the person is first. */
async function change(deps: MethodsDeps, wanted: Wanted, confirmedNow = false): Promise<MethodsView> {
  const state = deps.state("confirmed");
  if (!state) return confirmedNow ? { step: "idle", error: "unavailable" } : confirm(deps, {}, wanted);
  // Each branch awaits its own call so that its answer keeps its type.
  if (wanted.action === "email") {
    const result = await deps.startEmail({ state, email: wanted.email, language: wanted.language });
    if (!result.ok) return refusedChange(deps, wanted, result, confirmedNow);
    deps.saveState("email", result.data.state);
    return { step: "email_code", wanted };
  }
  if (wanted.action === "suspend" || wanted.action === "unsuspend") {
    const suspended = wanted.action === "suspend";
    const result = await deps.suspend(wanted.workspace, suspended, { reason: wanted.reason, confirmation: state });
    if (!result.ok) return refusedChange(deps, wanted, result, confirmedNow);
    return { step: "idle", done: suspended ? "suspended" : "unsuspended" };
  }
  if (wanted.action === "lock" || wanted.action === "unlock" || wanted.action === "close") {
    const result = await deps.account(wanted.account, wanted.action, { reason: wanted.reason, confirmation: state });
    if (!result.ok) return refusedChange(deps, wanted, result, confirmedNow);
    return { step: "idle", done: wanted.action === "lock" ? "locked" : wanted.action === "unlock" ? "unlocked" : "closed" };
  }
  if (wanted.action === "add") {
    const result = await deps.add({ state, method: wanted.method });
    if (!result.ok) return refusedChange(deps, wanted, result, confirmedNow);
    deps.saveState("confirmed", result.data.state);
    const setup = await setupView(result.data);
    return setup ? { step: "setup", wanted, setup } : { step: "idle", error: "unavailable" };
  }
  const result = await deps.remove({ state, method: wanted.method, ...(wanted.id ? { id: wanted.id } : {}) });
  if (!result.ok) return refusedChange(deps, wanted, result, confirmedNow);
  return { step: "idle", done: "removed" };
}

type Failure = Extract<ApiResult<unknown>, { ok: false }>;

async function refusedChange(deps: MethodsDeps, wanted: Wanted, failure: Failure, confirmedNow: boolean): Promise<MethodsView> {
  if (failure.code === "last_sign_in_method") return { step: "idle", error: "last" };
  if (failure.code === "last_owner" || failure.code === "account_closed" || failure.code === "conflict") return { step: "idle", error: failure.code };
  if (failure.code === "sign_in_expired") {
    deps.clearState("confirmed");
    if (!confirmedNow) return confirm(deps, {}, wanted);
  }
  return { step: "idle", error: errorFor(failure) };
}

/** Starts the confirmation (an empty body) or sends its next answer. */
async function confirm(
  deps: MethodsDeps,
  body: Schemas["SignInMethodConfirm"],
  wanted: Wanted | undefined,
  prev?: MethodsView,
): Promise<MethodsView> {
  const result = await deps.confirm(body);
  if (!result.ok) {
    const error = errorFor(result);
    if (error === "failed" && prev) return { ...prev, error: "confirm_failed" };
    if ((error === "wrong_code" || error === "invalid" || error === "limited") && prev) return { ...prev, error };
    deps.clearState("confirming");
    return { step: "idle", error };
  }
  const { next, state } = result.data;
  if (!state || next === "setup_required" || next === "provider_unlinked" || next === "email_code") return { step: "idle", error: "unavailable" };
  if (next === "done") {
    deps.clearState("confirming");
    deps.saveState("confirmed", state);
    return wanted ? change(deps, wanted, true) : { step: "idle" };
  }
  deps.saveState("confirming", state);
  return {
    step: next,
    wanted,
    ...(next === "passkey" ? { passwordAllowed: result.data.password_allowed ?? false } : {}),
    ...(result.data.webauthn_options ? { webauthn: result.data.webauthn_options } : {}),
  };
}

async function finish(deps: MethodsDeps, prev: MethodsView, form: FormData): Promise<MethodsView> {
  const state = deps.state("confirmed");
  if (!state) return { step: "idle", error: "expired" };
  const credential = parseCredential(form.get("credential"));
  const app = prev.setup?.method === "authenticator_app";
  if (!app && !credential) return { ...prev, error: "confirm_failed" };
  const result = await deps.finish(app ? { state, code: digits(form) } : { state, credential });
  if (result.ok) return { step: "idle", done: "added" };
  const error = errorFor(result);
  if (error === "expired") deps.clearState("confirmed");
  if (error === "expired" || error === "locked") return { step: "idle", error };
  return { ...prev, error: error === "failed" ? "confirm_failed" : error };
}

/** The code emailed to the new address. */
async function finishEmail(deps: MethodsDeps, prev: MethodsView, form: FormData): Promise<MethodsView> {
  const state = deps.state("email");
  if (!state) return { step: "idle", error: "expired" };
  const code = digits(form);
  if (!/^[0-9]{6}$/.test(code)) return { ...prev, error: "wrong_code" };
  const result = await deps.finishEmail({ state, code });
  if (result.ok) {
    deps.clearState("email");
    return { step: "idle", done: "email_changed" };
  }
  const error = errorFor(result);
  if (error === "wrong_code" || error === "limited") return { ...prev, error };
  deps.clearState("email");
  return { step: "idle", error };
}
