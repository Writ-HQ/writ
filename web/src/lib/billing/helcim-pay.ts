// HelcimPay.js, Helcim's card form (decision 0087). The API starts a card
// check and answers its checkout token; this opens Helcim's form for it
// in an iframe over the page and resolves with the transaction id Helcim
// posts back, which the API then reads back from Helcim itself. Card
// numbers never reach Writ.
//
// The message's origin is not checked: Helcim does not document it. A
// forged message gains nothing, because the API only accepts a
// transaction that Helcim confirms is an approved card check for this
// workspace's customer, made after the check started.

export const HELCIM_PAY_SCRIPT = "https://secure.helcim.app/helcim-pay/services/start.js";
const IFRAME_ID = "helcimPayIframe";

export type HelcimPayResult = { kind: "success"; transactionId: string } | { kind: "declined" } | { kind: "closed" };

/**
 * What a window message says about the form for `token`: null when it is
 * not about that form. A success without a readable transaction id counts
 * as declined, so the owner can try again.
 */
export function readHelcimMessage(data: unknown, token: string): HelcimPayResult | null {
  if (typeof data !== "object" || data === null) return null;
  const { eventName, eventStatus, eventMessage } = data as Record<string, unknown>;
  if (eventName !== `helcim-pay-js-${token}`) return null;
  switch (eventStatus) {
    case "SUCCESS": {
      const id = transactionId(eventMessage);
      return id ? { kind: "success", transactionId: id } : { kind: "declined" };
    }
    case "ABORTED":
      return { kind: "declined" };
    case "HIDE":
      return { kind: "closed" };
    default:
      return null;
  }
}

// Helcim's message is the transaction response, as a JSON string or an
// object (its guides show both): { data: { data: { transactionId } } }.
function transactionId(message: unknown): string | null {
  let parsed: unknown = message;
  if (typeof message === "string") {
    try {
      parsed = JSON.parse(message);
    } catch {
      return null;
    }
  }
  const outer = (parsed as { data?: unknown } | null)?.data;
  const inner = (outer as { data?: unknown } | null | undefined)?.data;
  const id = (inner as { transactionId?: unknown } | null | undefined)?.transactionId;
  const text = typeof id === "number" ? String(id) : id;
  return typeof text === "string" && /^[A-Za-z0-9_-]{1,64}$/.test(text) ? text : null;
}

type HelcimWindow = Window & { appendHelcimPayIframe?: (token: string, allowExit?: boolean) => void };

let loading: Promise<void> | null = null;

/** Loads Helcim's script once. */
function loadScript(): Promise<void> {
  if ((window as HelcimWindow).appendHelcimPayIframe) return Promise.resolve();
  loading ??= new Promise<void>((resolve, reject) => {
    const script = document.createElement("script");
    script.src = HELCIM_PAY_SCRIPT;
    script.async = true;
    script.onload = () => resolve();
    script.onerror = () => {
      script.remove();
      loading = null;
      reject(new Error("HelcimPay.js did not load"));
    };
    document.head.appendChild(script);
  });
  return loading;
}

/**
 * Opens Helcim's form for the checkout token and resolves once the owner
 * is done with it: success with the transaction id, declined, or closed.
 * Rejects if Helcim's script cannot be loaded.
 */
export async function openHelcimPay(token: string): Promise<HelcimPayResult> {
  await loadScript();
  const append = (window as HelcimWindow).appendHelcimPayIframe;
  if (!append) throw new Error("HelcimPay.js did not load");
  return new Promise<HelcimPayResult>((resolve) => {
    let success: HelcimPayResult | null = null;
    const finish = (result: HelcimPayResult) => {
      window.removeEventListener("message", onMessage);
      document.getElementById(IFRAME_ID)?.remove();
      resolve(result);
    };
    const onMessage = (event: MessageEvent) => {
      const result = readHelcimMessage(event.data, token);
      if (!result) return;
      // Helcim shows its own confirmation after a success and sends HIDE
      // when it is closed; Writ goes on at once rather than waiting.
      if (result.kind === "success") {
        success = result;
        finish(result);
      } else if (!success) {
        finish(result);
      }
    };
    window.addEventListener("message", onMessage);
    append(token, true);
  });
}
