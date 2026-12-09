import { describe, expect, it } from "vitest";

import { createBody, cursorFrom, embedSnippet, emptyForm, formLink, formTitle, formToValues, pictureLink, tagNames, updateBody, type SignupForm } from "./forms";

const T1 = "11111111-1111-4111-8111-111111111111";
const T2 = "22222222-2222-4222-8222-222222222222";

const form: SignupForm = {
  id: "33333333-3333-4333-8333-333333333333",
  key: "aB3dE5fG7hJ9",
  name: "Spring newsletter",
  status: "open",
  en: { title: "Get our newsletter", intro: "News from the office." },
  fr: { title: "Recevez notre infolettre" },
  ask_phone: false,
  tag_ids: [T1],
  picture: null,
  stats: { pending: 2, confirmed: 14 },
  created_by: "44444444-4444-4444-8444-444444444444",
  created_at: "2026-11-30T15:00:00Z",
  updated_at: "2026-11-30T15:00:00Z",
};

describe("emptyForm", () => {
  it("starts open only when email is set up", () => {
    expect(emptyForm(true).status).toBe("open");
    expect(emptyForm(false).status).toBe("closed");
  });
});

describe("createBody", () => {
  it("trims text and drops repeated tags", () => {
    const v = { ...emptyForm(true), name: "  Town hall ", title_en: " Stay in touch ", intro_en: "\n", title_fr: "Restez informé", tag_ids: [T1, T1, T2] };
    expect(createBody(v)).toEqual({
      name: "Town hall",
      en: { title: "Stay in touch", intro: "", thanks: "", picture_alt: "" },
      fr: { title: "Restez informé", intro: "", thanks: "", picture_alt: "" },
      ask_phone: false,
      tag_ids: [T1, T2],
      status: "open",
    });
  });
});

describe("updateBody", () => {
  const before = formToValues(form);

  it("sends nothing when nothing changed", () => {
    expect(updateBody({ ...before, name: "Spring newsletter  ", tag_ids: [T1] }, before)).toEqual({});
  });

  it("sends a language whole when its title or intro changed", () => {
    expect(updateBody({ ...before, intro_fr: "Des nouvelles du bureau." }, before)).toEqual({
      fr: { title: "Recevez notre infolettre", intro: "Des nouvelles du bureau.", thanks: "", picture_alt: "" },
    });
  });

  it("replaces the tags, and sends the status and phone question", () => {
    expect(updateBody({ ...before, tag_ids: [T2], status: "closed", ask_phone: true }, before)).toEqual({ tag_ids: [T2], status: "closed", ask_phone: true });
  });

  it("ignores the order of tags", () => {
    const two = { ...before, tag_ids: [T1, T2] };
    expect(updateBody({ ...two, tag_ids: [T2, T1] }, two)).toEqual({});
  });
});

describe("formToValues", () => {
  it("reads a missing intro as empty", () => {
    expect(formToValues(form)).toMatchObject({ title_fr: "Recevez notre infolettre", intro_fr: "", intro_en: "News from the office." });
  });
});

describe("formLink", () => {
  it("points at the form's public page in a language", () => {
    expect(formLink("https://app.example.test/", "fr", form.key)).toBe("https://app.example.test/fr/forms/aB3dE5fG7hJ9");
    expect(formLink("https://app.example.test", "en", "a b")).toBe("https://app.example.test/en/forms/a%20b");
  });
});

describe("formTitle", () => {
  it("uses the reader's language, or the other when it is empty", () => {
    expect(formTitle(form, "fr")).toBe("Recevez notre infolettre");
    expect(formTitle(form, "en")).toBe("Get our newsletter");
    expect(formTitle({ en: { title: "" }, fr: { title: "Bonjour" } }, "en")).toBe("Bonjour");
  });
});

describe("tagNames", () => {
  it("names known tags and skips deleted ones", () => {
    expect(tagNames([T2, "gone", T1], [{ id: T1, name: "Newsletter" }, { id: T2, name: "Events" }])).toEqual(["Events", "Newsletter"]);
  });
});

describe("cursorFrom", () => {
  it("accepts one plausible cursor", () => {
    expect(cursorFrom("c2")).toBe("c2");
    expect(cursorFrom(["a", "b"])).toBeUndefined();
    expect(cursorFrom("")).toBeUndefined();
    expect(cursorFrom("x".repeat(501))).toBeUndefined();
  });
});

describe("landing page text", () => {
  it("sends a language whole when only its thank-you message or picture description changed", () => {
    const before = formToValues({ ...form, en: { ...form.en, thanks: "Thank you!" } });
    expect(before.thanks_en).toBe("Thank you!");
    expect(updateBody({ ...before, picture_alt_fr: "  Une rivière " }, before)).toEqual({
      fr: { title: "Recevez notre infolettre", intro: "", thanks: "", picture_alt: "Une rivière" },
    });
    expect(updateBody({ ...before, thanks_en: "See you Saturday" }, before).en).toEqual({
      title: "Get our newsletter",
      intro: "News from the office.",
      thanks: "See you Saturday",
      picture_alt: "",
    });
  });
});

describe("pictureLink", () => {
  it("asks the API for the open form's picture, named by its id", () => {
    expect(pictureLink("https://api.example.test/", "aB3dE5fG7hJ9", "p1")).toBe("https://api.example.test/v1/signup-form/picture?key=aB3dE5fG7hJ9&v=p1");
  });
});

describe("embedSnippet", () => {
  it("frames the embed page with the form's title, escaped", () => {
    const html = embedSnippet("https://app.example.test", "fr", "aB3dE5fG7hJ9", `Le "grand" <ménage> & plus`);
    expect(html).toContain(`src="https://app.example.test/fr/forms/aB3dE5fG7hJ9/embed"`);
    expect(html).toContain(`title="Le &quot;grand&quot; &lt;ménage&gt; &amp; plus"`);
    expect(html.startsWith("<iframe ")).toBe(true);
  });
});
