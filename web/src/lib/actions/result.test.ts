import { describe, expect, it } from "vitest";

import { fromFailure } from "./result";

describe("fromFailure", () => {
  it("keeps the API's code and which fields were wrong", () => {
    expect(
      fromFailure({
        ok: false,
        problem: "failed",
        status: 422,
        requestId: "req-1",
        code: "validation_failed",
        details: [
          { field: "email", code: "invalid", message: "English text, never shown" },
          { code: "required", message: "a detail with no field" },
        ],
      }),
    ).toEqual({ ok: false, error: "validation_failed", fields: { email: "invalid" }, requestId: "req-1" });
  });

  it("says unavailable when the API could not be reached, whatever else it said", () => {
    expect(fromFailure({ ok: false, problem: "unavailable", code: "service_unavailable" })).toEqual({ ok: false, error: "unavailable" });
  });

  it("says failed when there is no code to word", () => {
    expect(fromFailure({ ok: false, problem: "failed", status: 500 })).toEqual({ ok: false, error: "failed" });
  });
});
