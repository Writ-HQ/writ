import { describe, expect, it } from "vitest";

import { readHelcimMessage } from "./helcim-pay";

const token = "49702e8e38d5db9226b54f";
const response = { status: 200, data: { data: { transactionId: "17701631", status: "APPROVED", type: "verify" }, hash: "abc" } };

describe("readHelcimMessage", () => {
  it("reads the transaction id from a success, as a string or an object", () => {
    const name = `helcim-pay-js-${token}`;
    expect(readHelcimMessage({ eventName: name, eventStatus: "SUCCESS", eventMessage: JSON.stringify(response) }, token)).toEqual({
      kind: "success",
      transactionId: "17701631",
    });
    expect(readHelcimMessage({ eventName: name, eventStatus: "SUCCESS", eventMessage: response }, token)).toEqual({
      kind: "success",
      transactionId: "17701631",
    });
    expect(
      readHelcimMessage({ eventName: name, eventStatus: "SUCCESS", eventMessage: { data: { data: { transactionId: 25764674 } } } }, token),
    ).toEqual({ kind: "success", transactionId: "25764674" });
  });

  it("counts a success it cannot read as declined", () => {
    const name = `helcim-pay-js-${token}`;
    for (const eventMessage of ["not json", "{}", { data: {} }, { data: { data: { transactionId: "../x" } } }, null]) {
      expect(readHelcimMessage({ eventName: name, eventStatus: "SUCCESS", eventMessage }, token)).toEqual({ kind: "declined" });
    }
  });

  it("tells a decline from closing the form", () => {
    const name = `helcim-pay-js-${token}`;
    expect(readHelcimMessage({ eventName: name, eventStatus: "ABORTED", eventMessage: "HelcimPay.js transaction failed - declined" }, token)).toEqual({
      kind: "declined",
    });
    expect(readHelcimMessage({ eventName: name, eventStatus: "HIDE" }, token)).toEqual({ kind: "closed" });
  });

  it("ignores messages about other forms or not from Helcim", () => {
    expect(readHelcimMessage({ eventName: "helcim-pay-js-other", eventStatus: "SUCCESS", eventMessage: response }, token)).toBeNull();
    expect(readHelcimMessage({ eventName: `helcim-pay-js-${token}`, eventStatus: "LOADED" }, token)).toBeNull();
    expect(readHelcimMessage("helcim-pay-js", token)).toBeNull();
    expect(readHelcimMessage(null, token)).toBeNull();
  });
});
