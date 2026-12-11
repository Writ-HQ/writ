import type { components } from "../api/schema.gen";
import type { SetupView } from "./sign-in-steps";
import { totpQrCode } from "./totp-qr";

/**
 * What the page shows to add a second step, from the API's answer: an
 * app's QR code and key, or the options for a passkey or security key.
 * Undefined when the answer lacks them.
 */
export async function setupView(answer: components["schemas"]["SignInSetup"]): Promise<SetupView | undefined> {
  if (answer.method === "authenticator_app") {
    const qr = await totpQrCode(answer.totp_uri ?? "");
    return qr && answer.totp_secret ? { method: answer.method, qr, secret: answer.totp_secret } : undefined;
  }
  const creation = answer.webauthn_creation_options;
  return creation ? { method: answer.method, creation } : undefined;
}
