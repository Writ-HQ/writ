import type { components } from "../api/schema.gen";

// Documents on a case (decision 0036), as the case page handles them.
// Pure, so tests can check them. The API checks every rule again; these
// only let the page say what is wrong before sending.

type S = components["schemas"];
export type CaseDocument = S["CaseDocument"];

/** The API's limits (addCaseDocument). */
export const MAX_DOCUMENT_BYTES = 5 * 1024 * 1024;
export const MAX_DOCUMENT_NAME = 200;
/** What the file picker offers; the API goes by the bytes, not by this. */
export const DOCUMENT_ACCEPT = "application/pdf,image/jpeg,image/png,image/heic,.pdf,.jpg,.jpeg,.png,.heic";

/** What a file is by its first bytes, as the API reads them. */
export function documentKind(head: Uint8Array): "pdf" | "jpeg" | "png" | "heic" | null {
  const starts = (bytes: number[]) => head.length >= bytes.length && bytes.every((b, i) => head[i] === b);
  if (starts([0x25, 0x50, 0x44, 0x46, 0x2d])) return "pdf";
  if (starts([0xff, 0xd8, 0xff])) return "jpeg";
  if (starts([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) return "png";
  if (head.length >= 12 && String.fromCharCode(...head.subarray(4, 8)) === "ftyp") {
    const brand = String.fromCharCode(...head.subarray(8, 12));
    // The generic brands (mif1, msf1) may be AVIF: the API reads further.
    if (["heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1"].includes(brand)) return "heic";
  }
  return null;
}

export type DocumentProblem = "empty" | "too_large" | "not_document";

/** Why a file cannot be added, before sending it; null when it can. */
export function documentProblem(size: number, head: Uint8Array): DocumentProblem | null {
  if (size === 0) return "empty";
  if (size > MAX_DOCUMENT_BYTES) return "too_large";
  if (!documentKind(head)) return "not_document";
  return null;
}

/** The name a document gets from its file: the file's name, trimmed to fit. */
export function nameFromFile(fileName: string): string {
  const name = fileName.trim() || "Document";
  return [...name].slice(0, MAX_DOCUMENT_NAME).join("");
}

/** Whether a document can be opened: its scan passed, or there is none (development). */
export function canOpen(d: Pick<CaseDocument, "scan_status">): boolean {
  return d.scan_status === "clean" || d.scan_status === "unscanned";
}

/** Whether the page should look again soon: a scan is running. */
export function anyScanning(docs: readonly Pick<CaseDocument, "scan_status">[] | null): boolean {
  return (docs ?? []).some((d) => d.scan_status === "pending");
}

/** A size in KB or MB, one decimal for MB. */
export function sizeParts(bytes: number): { unit: "kb" | "mb"; value: number } {
  if (bytes < 1024 * 1024) return { unit: "kb", value: Math.max(1, Math.round(bytes / 1024)) };
  return { unit: "mb", value: Math.round((bytes / (1024 * 1024)) * 10) / 10 };
}
