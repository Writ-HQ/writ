import { describe, expect, it } from "vitest";

import { anyScanning, canOpen, documentKind, documentProblem, MAX_DOCUMENT_BYTES, nameFromFile, sizeParts } from "./documents";

const bytes = (...b: number[]) => new Uint8Array(b);
const ascii = (s: string) => new Uint8Array([...s].map((c) => c.charCodeAt(0)));

describe("documentKind", () => {
  it("reads the type from the bytes, as the API does", () => {
    expect(documentKind(ascii("%PDF-1.7\n"))).toBe("pdf");
    expect(documentKind(bytes(0xff, 0xd8, 0xff, 0xe0))).toBe("jpeg");
    expect(documentKind(bytes(0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a))).toBe("png");
    expect(documentKind(new Uint8Array([0, 0, 0, 24, ...ascii("ftypheic")]))).toBe("heic");
  });

  it("refuses anything else, whatever it is called", () => {
    expect(documentKind(ascii("<html>"))).toBeNull();
    expect(documentKind(ascii("PK\u0003\u0004"))).toBeNull();
    expect(documentKind(new Uint8Array([0, 0, 0, 24, ...ascii("ftypmp42")]))).toBeNull();
    expect(documentKind(bytes())).toBeNull();
  });
});

describe("documentProblem", () => {
  const pdf = ascii("%PDF-1.7");
  it("says what is wrong before sending", () => {
    expect(documentProblem(0, pdf)).toBe("empty");
    expect(documentProblem(MAX_DOCUMENT_BYTES + 1, pdf)).toBe("too_large");
    expect(documentProblem(10, ascii("hello"))).toBe("not_document");
    expect(documentProblem(MAX_DOCUMENT_BYTES, pdf)).toBeNull();
  });
});

describe("documents", () => {
  it("opens only what passed the scan, or has none", () => {
    expect(canOpen({ scan_status: "clean" })).toBe(true);
    expect(canOpen({ scan_status: "unscanned" })).toBe(true);
    for (const s of ["pending", "infected", "failed"] as const) expect(canOpen({ scan_status: s })).toBe(false);
  });

  it("looks again while a scan runs", () => {
    expect(anyScanning([{ scan_status: "clean" }, { scan_status: "pending" }])).toBe(true);
    expect(anyScanning([{ scan_status: "clean" }])).toBe(false);
    expect(anyScanning(null)).toBe(false);
  });

  it("names a document after its file, within the limit", () => {
    expect(nameFromFile(" Hydro bill.pdf ")).toBe("Hydro bill.pdf");
    expect(nameFromFile("")).toBe("Document");
    expect([...nameFromFile("é".repeat(300))]).toHaveLength(200);
  });

  it("sizes in KB under a megabyte, MB above", () => {
    expect(sizeParts(100)).toEqual({ unit: "kb", value: 1 });
    expect(sizeParts(300 * 1024)).toEqual({ unit: "kb", value: 300 });
    expect(sizeParts(2.5 * 1024 * 1024)).toEqual({ unit: "mb", value: 2.5 });
  });
});
