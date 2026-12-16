import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { routing } from "./routing";

// Every user-facing string exists in English and French. This test fails
// when a key is in one language and not the other, or is empty.

const messagesDir = join(import.meta.dirname, "..", "..", "messages");

type Messages = { [key: string]: string | Messages };

function load(locale: string): Messages {
  return JSON.parse(readFileSync(join(messagesDir, `${locale}.json`), "utf8")) as Messages;
}

// "HomePage.title" -> value, for every leaf.
function flatten(messages: Messages, prefix = ""): Map<string, unknown> {
  const out = new Map<string, unknown>();
  for (const [key, value] of Object.entries(messages)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (value !== null && typeof value === "object") {
      for (const [k, v] of flatten(value, path)) out.set(k, v);
    } else {
      out.set(path, value);
    }
  }
  return out;
}

describe("messages", () => {
  const byLocale = new Map(routing.locales.map((locale) => [locale, flatten(load(locale))]));
  const english = byLocale.get("en")!;

  it("has a file for every locale and no file for any other", () => {
    const files = readdirSync(messagesDir)
      .filter((name) => name.endsWith(".json"))
      .map((name) => name.replace(/\.json$/, ""))
      .sort();
    expect(files).toEqual([...routing.locales].sort());
  });

  // Keys whose French really is the same as the English. Anything else
  // identical in both files is taken to be English left untranslated.
  const sameInBothLanguages = new Set([
    // The same word, or a name, in both languages.
    "Metadata.title",
    "App.integrations.items.webhooks.name",
    "Features.screens.contacts.eyebrow",
    "NotFound.places.docs.title",
    "App.admin.system.checks.redis",
    "App.admin.system.providers.name",
    "App.admin.system.providers.sources.api",
    "App.admin.errors.services.api",
    "App.admin.errors.columns.occurrences",
    "App.admin.errors.columns.release",
    "App.admin.system.modes.ses",
    "App.admin.system.modes.helcim",
    "App.admin.system.modes.s3",
    "App.admin.system.modes.guardduty",
    "App.admin.system.purge.counts.documents",
    "App.admin.system.purge.counts.conversations",
    "App.admin.system.purge.counts.organisations",
    "App.person.timeline.sources.conversations",
    "App.person.timeline.kinds.note",
    "App.tasks.notes",
    "App.memberships.form.note",
    "App.shifts.places",
    "App.shifts.table.places",
    "App.shifts.volunteering.note",
    "App.petitions.count",
    "App.petitions.signatures.title",
    "App.petitions.table.signatures",
    "App.breaches.reportPage.exact",
    // The Commission d’accès à l’information du Québec has only a French name.
    "App.breaches.commissioners.quebec",
    "App.breaches.noticeText.commissioners.quebec",
    "App.person.timeline.platforms.facebook",
    "App.person.timeline.platforms.instagram",
    "LocaleSwitcher.en",
    "App.apiKeys.statuses.active",
    "App.settings.webhooks",
    "App.webhooks.title",
    "App.webhooks.description",
    "App.forms.picture.size",
    "App.email.automatic.body",
    "App.payments.table.date",
    "App.payments.table.person",
    "App.email.picture.size",
    "App.case.documents.title",
    "App.case.documents.kinds.pdf",
    "App.caseEmail.documents",
    "App.activity.writ",
    "App.activity.areas.social_thread",
    "App.accessReport.notes",
    "App.organisations.form.notes",
    "App.organisations.form.backTo",
    "App.person.relationships.roles.parent",
    "App.accessReport.documents",
    "App.accessReport.consentToActLevel.verbal",
    "LocaleSwitcher.fr",
    "Landing.nav.menu",
    "Landing.stats.languages.value",
    "Landing.stats.place.value",
    "Landing.overview.contacts.title",
    "Landing.footer.copyright",
    "Landing.mock.nav.contacts",
    "Landing.mock.volunteersValue",
    "Dashboard.nav.contacts",
    "App.inbox.platforms.facebook",
    "App.inbox.platforms.instagram",
    "App.inbox.kind.messages",
    "App.posts.platform.facebook",
    "App.posts.platform.instagram",
    "App.overview.platforms.facebook",
    "App.overview.platforms.instagram",
    "App.settings.fields.kinds.date",
    "App.post.page",
    "Dashboard.shell.sections",
    "Manifesto.entry.word",
    "Manifesto.entry.sound",
    "Manifesto.beliefs.b1.em",
    "Manifesto.beliefs.b1.after",
    "Manifesto.beliefs.b2.after",
    "Manifesto.beliefs.b3.after",
    "Manifesto.beliefs.b4.after",
    "Legal.missing.province",
    "Security.status.cert.title",
    "Features.pictures.form_en.language",
    "Features.pictures.form_en.title",
    "Features.pictures.form_en.field",
    "Features.pictures.form_en.button",
    "Features.pictures.form_fr.language",
    "Features.pictures.form_fr.title",
    "Features.pictures.form_fr.field",
    "Features.pictures.form_fr.button",
    "Brand.sections.logo",
    "Brand.logo.logo.title",
    "Brand.naming.writ.name",
  ]);

  it("fr is translated: no value is identical to en unless listed", () => {
    const french = byLocale.get("fr")!;
    const untranslated = [...english.entries()]
      .filter(([key, value]) => french.get(key) === value && !sameInBothLanguages.has(key))
      .map(([key]) => key);
    expect(untranslated).toEqual([]);
  });

  for (const locale of routing.locales) {
    it(`${locale} has exactly the same keys as en`, () => {
      const keys = [...byLocale.get(locale)!.keys()].sort();
      expect(keys).toEqual([...english.keys()].sort());
    });

    it(`${locale} has no empty or non-string values`, () => {
      const bad = [...byLocale.get(locale)!.entries()]
        .filter(([, value]) => typeof value !== "string" || value.trim() === "")
        .map(([key]) => key);
      expect(bad).toEqual([]);
    });
  }
});
