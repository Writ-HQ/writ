import { TERMS_VERSION } from "../../components/auth/terms-docs";
import type { ApiResult } from "../api/call";
import type { components } from "../api/schema.gen";
import { isToken } from "../workspace/team";
import { CALLBACK_ROUTE } from "./paths";
import { setupView } from "./setup-view";
import { errorFor, isSetupMethod, isSignInProvider, validAuthRequest, type SetupMethod, type SignInView } from "./sign-in-steps";

// One step of Writ's own sign-in (decision 0069), apart from Next.js so
// that it can be tested: the server action (app/[locale]/login/actions.ts)
// gives it the cookie and the API. The API decides everything; this
// passes the form on with the sealed state, keeps the next state, and
// hands the browser its callback when the sign-in is done. Never logs what
// was typed.

type SignInStep = components["schemas"]["SignInStep"];
type SignInSetup = components["schemas"]["SignInSetup"];
type SignInProviderStarted = components["schemas"]["SignInProviderStarted"];

type StepOperation =
  | "start"
  | "password"
  | "passkey"
  | "code"
  | "setup/finish"
  | "provider/finish"
  | "provider/sign-up"
  | "provider/sign-up/code";

export type SignInFlowDeps = {
  call: (operation: StepOperation, body: Record<string, unknown>) => Promise<ApiResult<SignInStep>>;
  /** POST /v1/sign-in/setup: starts adding a second step. */
  callSetup: (body: { state: string; method: SetupMethod }) => Promise<ApiResult<SignInSetup>>;
  /** POST /v1/sign-in/provider: starts signing in with Google, Microsoft or Facebook. */
  callProvider: (body: { auth_request_id: string; provider: string; language: "en" | "fr" }) => Promise<ApiResult<SignInProviderStarted>>;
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
  if (intent === "provider") return startProvider(deps, prev, form);
  if (intent === "start") {
    const authRequest = String(form.get("authRequest") ?? "");
    const email = String(form.get("email") ?? "").trim();
    if (!validAuthRequest(authRequest)) return { step: "email", error: "expired" };
    if (!email || email.length > 200) return { step: "email", error: "invalid" };
    result = await deps.call("start", {
      auth_request_id: authRequest,
      login_name: email,
      // To connect the provider's account they came back with.
      ...(form.get("connect") ? { state: deps.state() ?? "" } : {}),
    });
  } else {
    const state = deps.state();
    if (!state) return { step: "email", error: "expired" };
    switch (intent) {
      case "password":
        result = await deps.call("password", { state, password: String(form.get("password") ?? "") });
        break;
      case "provider_finish":
        result = await deps.call("provider/finish", {
          state,
          attempt: String(form.get("attempt") ?? ""),
          intent_id: String(form.get("id") ?? ""),
          intent_token: String(form.get("token") ?? ""),
        });
        break;
      case "provider_sign_up": {
        const [email, given_name, family_name] = ["email", "givenName", "familyName"].map((name) => String(form.get(name) ?? "").trim());
        if (!email || email.length > 200 || !given_name || given_name.length > 100 || !family_name || family_name.length > 100) {
          return { ...prev, error: "invalid" };
        }
        if (String(form.get("terms") ?? "") !== TERMS_VERSION) return { ...prev, error: "terms" };
        result = await deps.call("provider/sign-up", {
          state,
          email,
          given_name,
          family_name,
          language: language(form),
          terms_version: TERMS_VERSION,
          ...invitationOf(form),
        });
        break;
      }
      case "email_code": {
        const code = String(form.get("code") ?? "").replace(/\s/g, "");
        if (!/^[0-9]{6}$/.test(code)) return { ...prev, error: "wrong_code" };
        result = await deps.call("provider/sign-up/code", { state, code });
        break;
      }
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
  const view = signInView(deps, result.data);
  // Another code may be asked for, which needs their name and address again.
  return view.step === "email_code" ? { ...view, identity: prev.identity } : view;
}

/** The invitation the visitor opened, for creating an account: the API checks it. */
export function invitationOf(form: FormData): { invitation?: string } {
  const invitation = form.get("invitation");
  return isToken(invitation) ? { invitation } : {};
}

const language = (form: FormData): "en" | "fr" => (form.get("locale") === "fr" ? "fr" : "en");

/** Starts signing in with a provider: the browser goes there itself. */
async function startProvider(deps: SignInFlowDeps, prev: SignInView, form: FormData): Promise<SignInView> {
  const authRequest = String(form.get("authRequest") ?? "");
  const provider = form.get("provider");
  if (!validAuthRequest(authRequest)) return { ...prev, error: "expired" };
  if (!isSignInProvider(provider)) return { ...prev, error: "invalid" };
  const result = await deps.callProvider({ auth_request_id: authRequest, provider, language: language(form) });
  if (!result.ok) return { ...prev, error: errorFor(result) };
  deps.saveState(result.data.state);
  return { step: "done", callbackUrl: result.data.url };
}

/** The view for the API's step: keeps its state, or checks the callback. */
export function signInView(deps: Pick<SignInFlowDeps, "saveState" | "clearState" | "appUrl">, step: SignInStep): SignInView {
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
  const who = step.provider;
  return {
    step: step.next,
    ...(who
      ? {
          identity: {
            provider: who.provider,
            email: who.email ?? "",
            givenName: who.given_name ?? "",
            familyName: who.family_name ?? "",
            signUpOpen: who.sign_up_open,
          },
        }
      : {}),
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

/** Starts adding the chosen second step: the QR code, or the browser's options. */
async function startSetup(deps: SignInFlowDeps, prev: SignInView, state: string, method: string): Promise<SignInView> {
  if (!isSetupMethod(method)) return { ...prev, error: "invalid" };
  const result = await deps.callSetup({ state, method });
  if (!result.ok) return refused(deps, prev, result);
  deps.saveState(result.data.state);
  const setup = await setupView(result.data);
  if (!setup) return { ...prev, error: "unavailable" };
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
