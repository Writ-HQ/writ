import { describe, expect, it } from "vitest";

import { mailProblem } from "./email";
import { emptyTemplate, hasVersion, templateCreateBody, templateToForm, templateUpdateBody, type MailTemplate } from "./templates";

const saved: MailTemplate = {
  id: "0190c0de-0000-7000-8000-000000000001",
  name: "Monthly update",
  en: { subject: "Monthly update", body: "News from the office." },
  fr: null,
  created_by: "0190c0de-0000-7000-8000-000000000002",
  updated_by: "0190c0de-0000-7000-8000-000000000002",
  created_at: "2026-12-01T12:00:00Z",
  updated_at: "2026-12-01T12:00:00Z",
};

describe("templates", () => {
  it("needs one language written", () => {
    expect(hasVersion(emptyTemplate)).toBe(false);
    expect(hasVersion({ ...emptyTemplate, fr_subject: "Bonjour" })).toBe(true);
  });

  it("creates with only what was typed", () => {
    expect(templateCreateBody({ ...emptyTemplate, name: "  Update ", en_subject: " Hi ", en_body: "Body" })).toEqual({
      name: "Update",
      en: { subject: "Hi", body: "Body" },
    });
  });

  it("updates only what changed, clearing an emptied language", () => {
    const before = templateToForm({ ...saved, fr: { subject: "Mise à jour", body: "Des nouvelles." } });
    expect(templateUpdateBody(before, before)).toEqual({});
    expect(templateUpdateBody({ ...before, name: "June", fr_subject: "", fr_body: "" }, before)).toEqual({ name: "June", clear: ["fr"] });
    expect(templateUpdateBody({ ...before, en_body: "Other news." }, before)).toEqual({ en: { subject: "Monthly update", body: "Other news." } });
  });

  it("words the template failures itself", () => {
    expect(mailProblem("template", "conflict")).toBe("tooManyTemplates");
    expect(mailProblem("template", "validation_failed", { mailing_id: "invalid" })).toBe("noVersion");
    expect(mailProblem("save", "validation_failed", { template_id: "invalid" })).toBe("templateGone");
    expect(mailProblem("template", "permission_denied")).toBeNull();
  });
});
