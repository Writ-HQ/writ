import QRCode from "qrcode";

// The QR code an authenticator app scans while a second step is added
// (decision 0069, phase 2), drawn on the server so that the app's secret
// goes to no other service.

/** An otpauth://totp/ link as an SVG data URL, or undefined for anything else. */
export async function totpQrCode(uri: string): Promise<string | undefined> {
  if (!uri.startsWith("otpauth://totp/") || uri.length > 1000) return undefined;
  const svg = await QRCode.toString(uri, { type: "svg", errorCorrectionLevel: "M", margin: 2 });
  return `data:image/svg+xml;base64,${Buffer.from(svg).toString("base64")}`;
}
