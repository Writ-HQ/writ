import type { ApiFailure } from "../api/call";
import type { components } from "../api/schema.gen";

// Writ's own sign-in pages (decision 0069): what the page shows at each
// step, and the conversions around it. The API decides every step
// (POST /v1/sign-in/...); this only words its answers. Nothing here may
// hold an email address, a password or a code beyond the request.

/** The steps the page can show. */
export type SignInStepName = "email" | "password" | "passkey" | "code" | "security_key" | "setup_required" | "setup" | "provider" | "provider_unlinked" | "email_code" | "done";

/** A company whose account people can sign in with (phase 5). */
export type SignInProvider = components["schemas"]["SignInProvider"];

const PROVIDERS: readonly unknown[] = ["google", "microsoft", "facebook"] satisfies SignInProvider[];

export function isSignInProvider(value: unknown): value is SignInProvider {
  return PROVIDERS.includes(value);
}

/** A provider's account connected to no Writ account: what it says of itself. */
export type ProviderIdentity = {
  provider: SignInProvider;
  email: string;
  givenName: string;
  familyName: string;
  signUpOpen: boolean;
};

/** The second steps an account can add while signing in (phase 2). */
export type SetupMethod = "passkey" | "authenticator_app" | "security_key";

/**
 * Whether the sign-in methods page offers to add one of a kind: only where
 * the instance allows it, and for a passkey or an authenticator app only
 * while the person has none. Removing the last one offers it again.
 * Security keys can be added side by side.
 */
export function offersAdd(method: SetupMethod, canAdd: readonly string[], have: number): boolean {
  if (!canAdd.includes(method)) return false;
  return method === "security_key" || have === 0;
}

const SETUP_METHODS: readonly unknown[] = ["passkey", "authenticator_app", "security_key"] satisfies SetupMethod[];

export function isSetupMethod(value: unknown): value is SetupMethod {
  return SETUP_METHODS.includes(value);
}

/**
 * The day in the name the API gives a new passkey or security key
 * ("Passkey, 2026-12-11"), for the page to word in the person's language.
 * Undefined for a name that came from elsewhere.
 */
export function keyDay(name: string): Date | undefined {
  const day = /^(?:Passkey|Security key), (\d{4}-\d{2}-\d{2})$/.exec(name)?.[1];
  const date = day ? new Date(`${day}T00:00:00Z`) : undefined;
  return date && !Number.isNaN(date.getTime()) ? date : undefined;
}

/** A second step being added: what the page needs to finish it. */
export type SetupView = {
  method: SetupMethod;
  /** An authenticator app: its QR code, as an SVG data URL, and its key. */
  qr?: string;
  secret?: string;
  /** A passkey or security key: the options for navigator.credentials.create. */
  creation?: Record<string, unknown>;
};

/** Why a step was refused, as the page words it. */
export type SignInError =
  /** Wrong password, passkey or security key, or no such account: never told apart. */
  | "failed"
  /** Creating an account without agreeing to the terms as they are now (decision 0074). */
  | "terms"
  | "wrong_code"
  | "locked"
  /** The sign-in took too long or was tampered with: start again. */
  | "expired"
  | "limited"
  | "invalid"
  | "unavailable"
  /** The provider sent the visitor back without signing them in. */
  | "provider_failed"
  /** Creating an account: the visitor has one already. */
  | "account_exists"
  /** Creating an account: Zitadel's "Register allowed" is off. */
  | "closed"
  /** This site is not set up for its own sign-in pages. */
  | "not_set_up";

export type SignInView = {
  step: SignInStepName;
  /** With passkey at the first step: whether a password may be used instead. */
  passwordAllowed?: boolean;
  /** With passkey and security_key: the options for navigator.credentials.get. */
  webauthn?: Record<string, unknown>;
  /**
   * With setup_required and setup: the second steps this account may add
   * now. None with setup_required: it cannot add one here.
   */
  setupMethods?: SetupMethod[];
  /** With setup: the one being added. */
  setup?: SetupView;
  /** With provider_unlinked and email_code. */
  identity?: ProviderIdentity;
  error?: SignInError;
  /**
   * With done: this site's callback, with Zitadel's code. The browser goes
   * there itself, so that it sends the cookie kept for /api/auth; a
   * redirect from the server action would be followed on the server.
   */
  callbackUrl?: string;
};

/** The view for an API refusal. */
export function errorFor(failure: Pick<ApiFailure, "problem" | "status" | "code">): SignInError {
  switch (failure.code) {
    case "sign_in_failed":
      return "failed";
    case "wrong_code":
      return "wrong_code";
    case "sign_in_locked":
      return "locked";
    case "sign_in_expired":
      return "expired";
    case "rate_limited":
      return "limited";
    case "validation_failed":
      return "invalid";
    case "account_exists":
      return "account_exists";
    case "sign_up_closed":
      return "closed";
    case "provider_not_configured":
      return "not_set_up";
    // A wrong SIGNIN_CLIENT_KEY: the API answers as for an unknown path.
    case "not_found":
      return "not_set_up";
  }
  if (failure.problem === "not_configured") return "not_set_up";
  return "unavailable";
}

/**
 * The visitor's address, for the API's per-address limit: the last entry
 * of X-Forwarded-For, which the proxy nearest the web app wrote (Vercel
 * puts the visitor there; a load balancer appends it). Earlier entries
 * were written by the visitor and could be anything.
 */
export function visitorAddress(headers: Pick<Headers, "get">): string | undefined {
  const all = (headers.get("x-forwarded-for") ?? "")
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean);
  const last = all.at(-1);
  return last && last.length <= 64 && /^[0-9a-fA-F:.]+$/.test(last) ? last : undefined;
}

/** Zitadel's auth request ids are short and plain. */
export function validAuthRequest(value: string | undefined | null): value is string {
  return !!value && value.length <= 200 && /^[A-Za-z0-9_-]+$/.test(value);
}

// --- WebAuthn (in the browser) ----------------------------------------------

export function fromBase64Url(value: string): Uint8Array<ArrayBuffer> {
  const b64 = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = b64 + "===".slice((b64.length + 3) % 4);
  return Uint8Array.from(atob(padded), (c) => c.charCodeAt(0));
}

export function toBase64Url(bytes: ArrayBuffer | Uint8Array): string {
  const view = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
  let text = "";
  for (const b of view) text += String.fromCharCode(b);
  return btoa(text).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

type JsonCredentialDescriptor = { type: string; id: string; transports?: string[] };

/**
 * navigator.credentials.get's options from Zitadel's, whose binary fields
 * are base64url: `{ publicKey: { challenge, allowCredentials, rpId, ... } }`.
 */
export function requestOptions(options: Record<string, unknown>): CredentialRequestOptions {
  const pk = (options.publicKey ?? {}) as Record<string, unknown>;
  const allow = (pk.allowCredentials as JsonCredentialDescriptor[] | undefined) ?? [];
  return {
    publicKey: {
      ...(pk as object),
      challenge: fromBase64Url(String(pk.challenge ?? "")),
      allowCredentials: allow.map((c) => ({
        type: "public-key" as const,
        id: fromBase64Url(c.id),
        ...(c.transports ? { transports: c.transports as AuthenticatorTransport[] } : {}),
      })),
    } as PublicKeyCredentialRequestOptions,
  };
}

type Assertion = {
  id: string;
  rawId: ArrayBuffer;
  type: string;
  response: {
    authenticatorData: ArrayBuffer;
    clientDataJSON: ArrayBuffer;
    signature: ArrayBuffer;
    userHandle: ArrayBuffer | null;
  };
};

/** The browser's answer in WebAuthn's JSON form, as Zitadel checks it. */
export function assertionJSON(credential: Assertion): Record<string, unknown> {
  const r = credential.response;
  return {
    id: credential.id,
    rawId: toBase64Url(credential.rawId),
    type: credential.type,
    response: {
      authenticatorData: toBase64Url(r.authenticatorData),
      clientDataJSON: toBase64Url(r.clientDataJSON),
      signature: toBase64Url(r.signature),
      userHandle: r.userHandle ? toBase64Url(r.userHandle) : null,
    },
  };
}

type JsonCreationUser = { id: string; name: string; displayName: string };

/**
 * navigator.credentials.create's options from Zitadel's, whose binary
 * fields (challenge, user.id, excludeCredentials' ids) are base64url.
 */
export function creationOptions(options: Record<string, unknown>): CredentialCreationOptions {
  const pk = (options.publicKey ?? {}) as Record<string, unknown>;
  const user = (pk.user ?? {}) as JsonCreationUser;
  const exclude = (pk.excludeCredentials as JsonCredentialDescriptor[] | undefined) ?? [];
  return {
    publicKey: {
      ...(pk as object),
      challenge: fromBase64Url(String(pk.challenge ?? "")),
      user: { ...user, id: fromBase64Url(String(user.id ?? "")) },
      excludeCredentials: exclude.map((c) => ({
        type: "public-key" as const,
        id: fromBase64Url(c.id),
        ...(c.transports ? { transports: c.transports as AuthenticatorTransport[] } : {}),
      })),
    } as unknown as PublicKeyCredentialCreationOptions,
  };
}

type Attestation = {
  id: string;
  rawId: ArrayBuffer;
  type: string;
  response: { attestationObject: ArrayBuffer; clientDataJSON: ArrayBuffer };
};

/** A new credential in WebAuthn's JSON form, as Zitadel registers it. */
export function attestationJSON(credential: Attestation): Record<string, unknown> {
  return {
    id: credential.id,
    rawId: toBase64Url(credential.rawId),
    type: credential.type,
    response: {
      attestationObject: toBase64Url(credential.response.attestationObject),
      clientDataJSON: toBase64Url(credential.response.clientDataJSON),
    },
  };
}
