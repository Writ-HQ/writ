import type { ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import { CALLBACK_ROUTE } from "./paths";
import { errorFor, validAuthRequest, type SetupMethod, type SetupView, type SignInView } from "./sign-in-steps";
import { totpQrCode } from "./totp-qr";

// One step of Writ's own sign-in (decision 0069), apart from Next.js so
// that it can be tested: the server action (app/[locale]/login/actions.ts)
// gives it the cookie and the API. The API decides everything; this
// passes the form on with the sealed state, keeps the next state, and
// hands the browser its callback when the sign-in is done. Never logs what
// was typed.

type SignInStep = components["schemas"]["SignInStep"];
type SignInSetup = components["schemas"]["SignInSetup"];

export type SignInFlowDeps = {
  call: (operation: "start" | "password" | "passkey" | "code" | "setup/finish", body: Record<string, unknown>) => Promise<ApiResult<SignInStep>>;
  /** POST /v1/sign-in/setup: starts adding a second step. */
  callSetup: (body: { state: string; method: SetupMethod }) => Promise<ApiResult<SignInSetup>>;
  /** The API's sealed state, from the cookie. */
  state: () => string | undefined;
  saveState: (state: string) => void;
  clearState: () => void;
  /** This site's origin: the callback must be on it. */
  appUrl: URL;
};

export async function runSignInStep(deps: SignInFlowDeps, prev: SignInView, form: FormData): Promise<SignInView> {
  const intent = String(form.get("intent") ?? "");
  let result: ApiResult<SignInStep>;
  if (intent === "start") {
    const authRequest = String(form.get("authRequest") ?? "");
    const email = String(form.get("email") ?? "").trim();
    if (!validAuthRequest(authRequest)) return { step: "email", error: "expired" };
    if (!email || email.length > 200) return { step: "email", error: "invalid" };
    result = await deps.call("start", { auth_request_id: authRequest, login_name: email });
  } else {
    const state = deps.state();
    if (!state) return { step: "email", error: "expired" };
    switch (intent) {
      case "password":
        result = await deps.call("password", { state, password: String(form.get("password") ?? "") });
        break;
      case "code":
        result = await deps.call("code", { state, code: String(form.get("code") ?? "").replace(/\s/g, "") });
        break;
      case "passkey": {
        const credential = parseCredential(form.get("credential"));
        if (!credential) return { ...prev, error: "failed" };
        result = await deps.call("passkey", { state, credential });
        break;
      }
      case "setup":
        return startSetup(deps, prev, state, String(form.get("method") ?? ""));
      case "setup_finish": {
        if (prev.setup?.method === "authenticator_app") {
          result = await deps.call("setup/finish", { state, code: String(form.get("code") ?? "").replace(/\s/g, "") });
        } else {
          const credential = parseCredential(form.get("credential"));
          if (!credential) return { ...prev, error: "failed" };
          result = await deps.call("setup/finish", { state, credential });
        }
        break;
      }
      default:
        return { ...prev, error: "invalid" };
    }
  }

  if (!result.ok) return refused(deps, prev, result);
  const step = result.data;
  if (step.next === "done") {
    deps.clearState();
    const callback = step.callback_url ?? "";
    // Only ever back to this site's own callback.
    if (!callback.startsWith(new URL(CALLBACK_ROUTE, deps.appUrl).href + "?")) {
      console.error("sign-in: the callback is not this site's");
      return { step: "email", error: "unavailable" };
    }
    return { step: "done", callbackUrl: callback };
  }
  if (step.state) deps.saveState(step.state);
  else deps.clearState();
  return {
    step: step.next,
    ...(step.next === "passkey" ? { passwordAllowed: step.password_allowed ?? false } : {}),
    ...(step.webauthn_options ? { webauthn: step.webauthn_options } : {}),
    ...(step.next === "setup_required" ? { setupMethods: step.setup_methods ?? [] } : {}),
  };
}

/** The view for a refusal: an expired sign-in starts again. */
function refused(deps: SignInFlowDeps, prev: SignInView, failure: Parameters<typeof errorFor>[0]): SignInView {
  const error = errorFor(failure);
  if (error === "expired" || error === "locked") deps.clearState();
  // Starting again is the only way on from an expired sign-in.
  return error === "expired" ? { step: "email", error } : { ...prev, error };
}

const SETUP_METHODS: readonly string[] = ["passkey", "authenticator_app", "security_key"] satisfies SetupMethod[];

/** Starts adding the chosen second step: the QR code, or the browser's options. */
async function startSetup(deps: SignInFlowDeps, prev: SignInView, state: string, method: string): Promise<SignInView> {
  if (!SETUP_METHODS.includes(method)) return { ...prev, error: "invalid" };
  const result = await deps.callSetup({ state, method: method as SetupMethod });
  if (!result.ok) return refused(deps, prev, result);
  const answer = result.data;
  deps.saveState(answer.state);
  const setup: SetupView = { method: answer.method };
  if (answer.method === "authenticator_app") {
    const qr = await totpQrCode(answer.totp_uri ?? "");
    if (!qr || !answer.totp_secret) return { ...prev, error: "unavailable" };
    setup.qr = qr;
    setup.secret = answer.totp_secret;
  } else {
    if (!answer.webauthn_creation_options) return { ...prev, error: "unavailable" };
    setup.creation = answer.webauthn_creation_options;
  }
  return { step: "setup", setupMethods: prev.setupMethods, setup };
}

/** The browser's credential, as JSON from the passkey step; at most 16 KB. */
export function parseCredential(value: FormDataEntryValue | null): Record<string, unknown> | undefined {
  if (typeof value !== "string" || value.length > 16_384) return undefined;
  try {
    const parsed: unknown = JSON.parse(value);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : undefined;
  } catch {
    return undefined;
  }
}
