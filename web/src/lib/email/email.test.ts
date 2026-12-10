import { describe, expect, it } from "vitest";

import {
  isUnsent,
  scheduleBlocker,
  scheduleProblem,
  audienceKey,
  mailingPictureSrc,
  resultLines,
  audienceOf,
  audienceParts,
  createBody,
  cursorFrom,
  emptyMailing,
  canChoose,
  clickRate,
  fallbackAt,
  formFieldOf,
  groupsBusy,
  isGoing,
  refreshEvery,
  TEST_WAITS,
  testOf,
  testProblems,
  testSplit,
  languagesOf,
  listQuery,
  mailProblem,
  mailingToForm,
  progressOf,
  sendBlocker,
  settingsBody,
  settingsToForm,
  testBlocker,
  type Mailing,
  type MailingStats,
  type Reach,
  updateBody,
  versionProblems,
  writtenIn,
} from "./email";

const L1 = "11111111-1111-4111-8111-111111111111";
const L2 = "22222222-2222-4222-8222-222222222222";

const zero: MailingStats = {
  waiting: 0,
  sent: 0,
  failed: 0,
  cancelled: 0,
  delivered: 0,
  bounced: 0,
  complained: 0,
  opened: 0,
  clicked: 0,
  unsubscribed: 0,
};

const mailing: Mailing = {
  id: "m1",
  name: "Spring newsletter",
  status: "draft",
  en: {
    subject: "Office hours this spring",
    body: "Hello,\n\nOur office is open.",
  },
  fr: null,
  list_id: L1,
  require_opt_in: true,
  recipient_count: null,
  picture: null,
  ab_test: null,
  stats: null,
  stats_by_variant: null,
  test_ends_at: null,
  review_requested_at: null,
  review_refusal: null,
  held_until: null,
  winner: null,
  created_by: "u1",
  sent_by: null,
  started_at: null,
  finished_at: null,
  scheduled_at: null,
  scheduled_by: null,
  schedule_failure: null,
  created_at: "2026-11-01T12:00:00Z",
  updated_at: "2026-11-02T12:00:00Z",
};

describe("the list", () => {
  it("reads the cursor from the URL and ignores anything odd", () => {
    expect(cursorFrom({ after: "c2" })).toBe("c2");
    expect(cursorFrom({})).toBeNull();
    expect(cursorFrom({ after: ["a", "b"] })).toBeNull();
    expect(cursorFrom({ after: "x".repeat(501) })).toBeNull();
  });

  it("asks for a page of 50, from the cursor when there is one", () => {
    expect(listQuery(null)).toEqual({ limit: 50 });
    expect(listQuery("c2")).toEqual({ limit: 50, cursor: "c2" });
  });

  it("says which languages a mailing is written in, English first", () => {
    expect(languagesOf(mailing)).toEqual(["en"]);
    expect(
      languagesOf({
        en: mailing.en,
        fr: { subject: "Heures", body: "Bonjour" },
      }),
    ).toEqual(["en", "fr"]);
    expect(languagesOf({ en: null, fr: null })).toEqual([]);
  });

  it("keeps reloading while sending, and more slowly while a test waits", () => {
    expect(refreshEvery({ status: "sending", stats_by_variant: null })).toBe(4000);
    const groups = {
      a: { ...zero, sent: 100 },
      b: { ...zero, sent: 99, waiting: 1 },
    };
    expect(refreshEvery({ status: "testing", stats_by_variant: groups })).toBe(4000);
    expect(
      refreshEvery({
        status: "testing",
        stats_by_variant: { ...groups, b: { ...zero, sent: 100 } },
      }),
    ).toBe(60_000);
    for (const s of ["draft", "scheduled", "sent", "cancelled"] as const) expect(refreshEvery({ status: s, stats_by_variant: null })).toBeNull();
    expect(isGoing("testing")).toBe(true);
    expect(isGoing("sending")).toBe(true);
    expect(isGoing("sent")).toBe(false);
  });

  it("names the audience, and a list that no longer exists", () => {
    const lists = [{ id: L1, name: "Neighbourhood updates" }];
    expect(audienceOf(null, lists)).toEqual({ kind: "everyone" });
    expect(audienceOf(L1, lists)).toEqual({
      kind: "list",
      name: "Neighbourhood updates",
    });
    expect(audienceOf(L2, lists)).toEqual({ kind: "deletedList" });
  });
});

describe("progressOf", () => {
  it("has nothing to show for a draft", () => {
    expect(progressOf(mailing)).toBeNull();
  });

  it("counts sent, failed and stopped as done", () => {
    expect(
      progressOf({
        recipient_count: 200,
        stats: { ...zero, sent: 90, failed: 5, cancelled: 5, waiting: 100 },
      }),
    ).toEqual({ total: 200, done: 100, percent: 50 });
  });

  it("rounds down, so it says 100% only when every one is done", () => {
    expect(
      progressOf({
        recipient_count: 3,
        stats: { ...zero, sent: 2, waiting: 1 },
      })?.percent,
    ).toBe(66);
    expect(
      progressOf({
        recipient_count: 1000,
        stats: { ...zero, sent: 999, waiting: 1 },
      })?.percent,
    ).toBe(99);
    expect(
      progressOf({ recipient_count: 3, stats: { ...zero, sent: 3 } })?.percent,
    ).toBe(100);
  });

  it("copes with no recipients and with counts the total does not cover", () => {
    expect(progressOf({ recipient_count: 0, stats: zero })).toEqual({
      total: 0,
      done: 0,
      percent: 100,
    });
    expect(
      progressOf({
        recipient_count: null,
        stats: { ...zero, sent: 4, waiting: 6 },
      }),
    ).toEqual({ total: 10, done: 4, percent: 40 });
  });
});

describe("the draft form", () => {
  it("starts with opt-in required and everyone as the audience", () => {
    expect(emptyMailing.require_opt_in).toBe(true);
    expect(emptyMailing.list_id).toBe("");
  });

  it("reads a mailing into the form", () => {
    expect(mailingToForm(mailing)).toEqual({
      name: "Spring newsletter",
      en_subject: "Office hours this spring",
      en_body: "Hello,\n\nOur office is open.",
      fr_subject: "",
      fr_body: "",
      list_id: L1,
      require_opt_in: true,
      test_on: false,
      en_subject_b: "",
      fr_subject_b: "",
      test_share: "20",
      test_wait: "4",
    });
    expect(
      mailingToForm({
        ...mailing,
        ab_test: {
          subject_en: "Come see us",
          subject_fr: null,
          share: 10,
          wait_hours: 2,
        },
      }),
    ).toMatchObject({
      test_on: true,
      en_subject_b: "Come see us",
      fr_subject_b: "",
      test_share: "10",
      test_wait: "2",
    });
  });

  it("wants a version whole or not at all", () => {
    expect(versionProblems(emptyMailing)).toEqual({});
    expect(versionProblems({ ...emptyMailing, en_subject: "Hello" })).toEqual({
      en_body: "required",
    });
    expect(
      versionProblems({ ...emptyMailing, fr_body: "  Bonjour  " }),
    ).toEqual({ fr_subject: "required" });
    expect(
      versionProblems({ ...emptyMailing, en_subject: " ", en_body: " " }),
    ).toEqual({});
  });

  it("creates with only what was typed", () => {
    expect(createBody({ ...emptyMailing, name: "  Spring  " })).toEqual({
      name: "Spring",
      require_opt_in: true,
    });
    expect(
      createBody({
        ...emptyMailing,
        name: "Spring",
        fr_subject: " Heures ",
        fr_body: "Bonjour",
        list_id: L1,
        require_opt_in: false,
      }),
    ).toEqual({
      name: "Spring",
      fr: { subject: "Heures", body: "Bonjour" },
      list_id: L1,
      require_opt_in: false,
    });
  });

  it("sends nothing when nothing changed", () => {
    const before = mailingToForm(mailing);
    expect(updateBody({ ...before, name: ` ${before.name} ` }, before)).toEqual(
      {},
    );
  });

  it("sends a changed version whole, and clears an emptied one", () => {
    const before = mailingToForm(mailing);
    expect(
      updateBody(
        {
          ...before,
          en_body: "New text",
          fr_subject: "Heures",
          fr_body: "Bonjour",
        },
        before,
      ),
    ).toEqual({
      en: { subject: "Office hours this spring", body: "New text" },
      fr: { subject: "Heures", body: "Bonjour" },
    });
    expect(
      updateBody({ ...before, en_subject: "", en_body: "" }, before),
    ).toEqual({ clear: ["en"] });
  });

  it("clears the list for everyone, and sends the opt-in choice when it changes", () => {
    const before = mailingToForm(mailing);
    expect(
      updateBody({ ...before, list_id: "", require_opt_in: false }, before),
    ).toEqual({ require_opt_in: false, clear: ["list_id"] });
    expect(
      updateBody({ ...before, list_id: L2, name: "Renamed" }, before),
    ).toEqual({ name: "Renamed", list_id: L2 });
  });
});

describe("mail settings", () => {
  it("starts empty when not set", () => {
    expect(settingsToForm(null)).toEqual({
      from_name: "",
      reply_to: "",
      postal_address: "",
    });
    expect(
      settingsToForm({
        configured: false,
        clicks_counted: false,
        from_name: null,
        reply_to: null,
        postal_address: null,
        updated_at: null,
      }),
    ).toEqual({
      from_name: "",
      reply_to: "",
      postal_address: "",
    });
  });

  it("trims, and keeps the postal address one line per line", () => {
    expect(
      settingsBody({
        from_name: " Riverside Community Office ",
        reply_to: " office@example.test ",
        postal_address: " 100 Example St \r\n\n Ottawa ON K1A 0A1 \n",
      }),
    ).toEqual({
      from_name: "Riverside Community Office",
      reply_to: "office@example.test",
      postal_address: "100 Example St\nOttawa ON K1A 0A1",
    });
  });
});

describe("mailProblem", () => {
  it("says email is not set up when sending or testing is refused with 503", () => {
    expect(mailProblem("send", "provider_not_configured")).toBe(
      "notConfigured",
    );
    expect(mailProblem("test", "provider_not_configured")).toBe(
      "notConfigured",
    );
    // An outage is not "not set up": the app's general words say to try again.
    expect(mailProblem("send", "service_unavailable")).toBeNull();
    expect(mailProblem("save", "service_unavailable")).toBeNull();
  });

  it("words no recipients and missing settings", () => {
    expect(mailProblem("send", "no_recipients")).toBe("noRecipients");
    expect(mailProblem("send", "mail_settings_required")).toBe(
      "settingsRequired",
    );
    expect(mailProblem("test", "mail_settings_required")).toBe(
      "settingsRequired",
    );
  });

  it("says what is wrong with a draft that cannot go", () => {
    expect(
      mailProblem("send", "validation_failed", { list_id: "invalid" }),
    ).toBe("listGone");
    expect(mailProblem("send", "validation_failed", { en: "invalid" })).toBe(
      "noVersion",
    );
    expect(mailProblem("test", "validation_failed", { en: "invalid" })).toBe(
      "noVersion",
    );
    expect(
      mailProblem("save", "validation_failed", { name: "invalid" }),
    ).toBeNull();
  });

  it("reads a conflict by what was being done", () => {
    expect(mailProblem("test", "conflict")).toBe("noVerifiedAddress");
    expect(mailProblem("cancel", "conflict")).toBe("notSending");
    expect(mailProblem("send", "conflict")).toBe("notDraft");
    expect(mailProblem("save", "conflict")).toBe("notDraft");
  });

  it("leaves everything else to the app's general words", () => {
    expect(mailProblem("send", "unavailable")).toBeNull();
    expect(mailProblem("settings", "permission_denied")).toBeNull();
  });
});

describe("audienceParts", () => {
  it("lists the versions someone would get, in order", () => {
    expect(audienceParts({ count: 15, en: 12, fr: 3, both: 0, test_group: null })).toEqual([
      { version: "en", count: 12 },
      { version: "fr", count: 3 },
    ]);
    expect(audienceParts({ count: 2, en: 0, fr: 0, both: 2, test_group: null })).toEqual([
      { version: "both", count: 2 },
    ]);
    expect(audienceParts({ count: 0, en: 0, fr: 0, both: 0, test_group: null })).toEqual([]);
  });
});

describe("audienceKey", () => {
  const saved = {
    ...emptyMailing,
    name: "Town hall",
    en_subject: "Town hall",
    en_body: "Monday.",
  };
  it("changes with what decides who a draft goes to, and in which language", () => {
    expect(writtenIn(saved)).toEqual(["en"]);
    const key = audienceKey(saved);
    expect(audienceKey({ ...saved, list_id: L1 })).not.toBe(key);
    expect(audienceKey({ ...saved, require_opt_in: false })).not.toBe(key);
    expect(
      audienceKey({ ...saved, fr_subject: "Assemblée", fr_body: "Lundi." }),
    ).not.toBe(key);
  });
  it("stays the same when only the words or the name change, so saving them does not count again", () => {
    expect(
      audienceKey({
        ...saved,
        name: "Renamed",
        en_subject: "Town hall!",
        en_body: "Tuesday.",
      }),
    ).toBe(audienceKey(saved));
    // A version with only a subject is not written.
    expect(audienceKey({ ...saved, fr_subject: "Assemblée" })).toBe(
      audienceKey(saved),
    );
  });
});

describe("send blockers", () => {
  const ready = {
    configured: true,
    dirty: false,
    written: 1,
    listMissing: false,
    requireOptIn: true,
  };
  const known = (count: number): Reach => ({
    state: "known",
    audience: { count, en: count, fr: 0, both: 0, test_group: null },
  });

  it("blocks a test only on the draft itself", () => {
    expect(testBlocker({ configured: false, dirty: true, written: 0 })).toBe(
      "settings",
    );
    expect(testBlocker({ configured: true, dirty: true, written: 0 })).toBe(
      "unsaved",
    );
    expect(testBlocker({ configured: true, dirty: false, written: 0 })).toBe(
      "noVersion",
    );
    expect(
      testBlocker({ configured: true, dirty: false, written: 2 }),
    ).toBeNull();
  });

  it("keeps Send disabled until the count is known and above zero", () => {
    expect(sendBlocker({ ...ready, reach: { state: "counting" } })).toBe(
      "counting",
    );
    expect(sendBlocker({ ...ready, reach: { state: "failed" } })).toBe(
      "countFailed",
    );
    expect(sendBlocker({ ...ready, reach: known(3) })).toBeNull();
  });

  it("words no one to send to by whether the draft needs opt-in", () => {
    expect(sendBlocker({ ...ready, reach: known(0) })).toBe("nobodyOptedIn");
    expect(
      sendBlocker({ ...ready, requireOptIn: false, reach: known(0) }),
    ).toBe("nobodyNotOptedOut");
  });

  it("puts the draft's own problems first", () => {
    expect(sendBlocker({ ...ready, configured: false, reach: known(0) })).toBe(
      "settings",
    );
    expect(
      sendBlocker({ ...ready, dirty: true, reach: { state: "counting" } }),
    ).toBe("unsaved");
    expect(
      sendBlocker({ ...ready, listMissing: true, reach: { state: "failed" } }),
    ).toBe("listGone");
  });
});

describe("scheduling", () => {
  const now = new Date("2026-12-10T15:00:00Z");

  it("treats a scheduled mailing as one that can still change", () => {
    expect(isUnsent("draft")).toBe(true);
    expect(isUnsent("scheduled")).toBe(true);
    expect(isUnsent("sending")).toBe(false);
    expect(isUnsent("sent")).toBe(false);
  });

  it("checks the time chosen as the API does", () => {
    expect(scheduleProblem(null, false, now)).toBe("required");
    expect(scheduleProblem(null, true, now)).toBe("invalid");
    expect(scheduleProblem("2026-12-10T15:00:30Z", true, now)).toBe("past");
    expect(scheduleProblem("2027-12-11T15:00:00Z", true, now)).toBe("tooFar");
    expect(scheduleProblem("2026-12-11T14:00:00Z", true, now)).toBeNull();
  });

  it("can't be scheduled until it could be tested, nor with its list deleted", () => {
    const ready = {
      configured: true,
      dirty: false,
      written: 1,
      listMissing: false,
    };
    expect(scheduleBlocker(ready)).toBeNull();
    expect(scheduleBlocker({ ...ready, dirty: true })).toBe("unsaved");
    expect(scheduleBlocker({ ...ready, listMissing: true })).toBe("listGone");
  });

  it("words its own failures", () => {
    expect(
      mailProblem("schedule", "validation_failed", { send_at: "invalid" }),
    ).toBe("badTime");
    expect(
      mailProblem("schedule", "validation_failed", { list_id: "invalid" }),
    ).toBe("listGone");
    expect(mailProblem("schedule", "conflict")).toBe("notDraft");
    expect(mailProblem("unschedule", "conflict")).toBe("notScheduled");
  });
});

describe("the picture", () => {
  it("is loaded through the app, a new link for each picture", () => {
    expect(mailingPictureSrc("fr", "m1", "p 1")).toBe("/fr/app/email/m1/picture?v=p%201");
  });
});

describe("results in plain words", () => {
  it("says nothing before anything is sent", () => {
    expect(resultLines(zero)).toEqual([]);
  });
  it("says once that nothing has been reported", () => {
    expect(resultLines({ ...zero, sent: 4 })).toEqual([{ key: "nothingYet" }]);
  });
  it("gives delivered against sent, then only what happened", () => {
    expect(resultLines({ ...zero, sent: 10, delivered: 8, bounced: 2, clicked: 3 })).toEqual([
      { key: "delivered", count: 8, of: 10 },
      { key: "bounced", count: 2 },
      { key: "clicked", count: 3 },
    ]);
    expect(resultLines({ ...zero, sent: 3, complained: 1, unsubscribed: 1 })).toEqual([
      { key: "complained", count: 1 },
      { key: "unsubscribed", count: 1 },
    ]);
  });
});

describe("subject tests", () => {
  const form = {
    ...mailingToForm(mailing),
    test_on: true,
    en_subject_b: " Come see us ",
    fr_subject_b: "Venez nous voir",
  };

  it("sends subject B only in the languages written", () => {
    expect(testOf(form)).toEqual({
      subject_en: "Come see us",
      subject_fr: null,
      share: 20,
      wait_hours: 4,
    });
    expect(testOf({ ...form, test_on: false })).toBeNull();
    expect(createBody(form).ab_test).toEqual({
      subject_en: "Come see us",
      subject_fr: null,
      share: 20,
      wait_hours: 4,
    });
    expect(createBody({ ...form, test_on: false })).not.toHaveProperty("ab_test");
  });

  it("sends the test whole when it changes, and clears it when turned off", () => {
    const before = mailingToForm({
      ...mailing,
      ab_test: {
        subject_en: "Come see us",
        subject_fr: null,
        share: 20,
        wait_hours: 4,
      },
    });
    expect(updateBody({ ...before }, before)).toEqual({});
    expect(updateBody({ ...before, test_share: "25" }, before)).toEqual({
      ab_test: {
        subject_en: "Come see us",
        subject_fr: null,
        share: 25,
        wait_hours: 4,
      },
    });
    expect(updateBody({ ...before, test_on: false }, before)).toEqual({
      clear: ["ab_test"],
    });
    // Adding French adds subject B in French with it.
    expect(
      updateBody(
        {
          ...before,
          fr_subject: "Heures",
          fr_body: "Bonjour",
          fr_subject_b: "Venez",
        },
        before,
      ),
    ).toEqual({
      fr: { subject: "Heures", body: "Bonjour" },
      ab_test: {
        subject_en: "Come see us",
        subject_fr: "Venez",
        share: 20,
        wait_hours: 4,
      },
    });
    // A test never on is never cleared.
    expect(updateBody({ ...mailingToForm(mailing), name: "Renamed" }, mailingToForm(mailing))).toEqual({ name: "Renamed" });
  });

  it("wants subject B in each language written, different from A", () => {
    expect(testProblems({ ...form, test_on: false, en_subject_b: "" })).toEqual({});
    expect(testProblems(form)).toEqual({});
    expect(testProblems({ ...form, en_subject_b: "  " })).toEqual({
      en_subject_b: "requiredB",
    });
    expect(testProblems({ ...form, en_subject_b: " Office hours this spring " })).toEqual({ en_subject_b: "sameAsA" });
    expect(testProblems({ ...form, en_subject: "", en_body: "" })).toEqual({
      test_on: "writeFirst",
    });
  });

  it("puts the API's test problems on the form's fields", () => {
    expect(formFieldOf("ab_test.subject_fr")).toBe("fr_subject_b");
    expect(formFieldOf("ab_test.share")).toBe("test_share");
    expect(formFieldOf("ab_test")).toBe("test_on");
    expect(formFieldOf("en.subject")).toBe("en_subject");
  });

  it("counts a test's groups and the rest", () => {
    const sent: Mailing = {
      ...mailing,
      status: "testing",
      recipient_count: 1000,
      stats_by_variant: {
        a: { ...zero, sent: 150, clicked: 12 },
        b: { ...zero, sent: 140, waiting: 10 },
      },
    };
    expect(testSplit(sent)).toEqual({ groups: 300, done: 290, rest: 700 });
    expect(testSplit(mailing)).toBeNull();
    expect(groupsBusy(sent)).toBe(true);
    expect(canChoose(sent)).toBe(false);
    const done = {
      ...sent,
      stats_by_variant: {
        a: sent.stats_by_variant!.a,
        b: { ...zero, sent: 150 },
      },
    };
    expect(canChoose(done)).toBe(true);
    expect(
      canChoose({
        ...done,
        winner: {
          variant: "a",
          how: "chosen",
          chosen_by: "u1",
          chosen_at: "2026-11-02T12:00:00Z",
        },
      }),
    ).toBe(false);
    expect(canChoose({ ...done, status: "sending" })).toBe(false);
  });

  it("works out click rates and when A goes by default", () => {
    expect(clickRate({ sent: 150, clicked: 12 })).toBe(8);
    expect(clickRate({ sent: 3, clicked: 1 })).toBe(33.3);
    expect(clickRate({ sent: 0, clicked: 0 })).toBeNull();
    expect(fallbackAt("2026-11-02T12:00:00Z")).toBe("2026-11-03T12:00:00.000Z");
  });

  it("refuses to send a test to fewer than 1,000 people", () => {
    const known = (count: number): Reach => ({
      state: "known",
      audience: { count, en: count, fr: 0, both: 0, test_group: 100 },
    });
    const d = {
      configured: true,
      dirty: false,
      written: 1,
      listMissing: false,
      requireOptIn: true,
    };
    expect(sendBlocker({ ...d, reach: known(999), testOn: true })).toBe("tooSmall");
    expect(sendBlocker({ ...d, reach: known(1000), testOn: true })).toBeNull();
    expect(sendBlocker({ ...d, reach: known(999) })).toBeNull();
  });

  it("refuses to schedule a test once its audience is known to be under 1,000", () => {
    const known = (count: number): Reach => ({ state: "known", audience: { count, en: count, fr: 0, both: 0, test_group: 100 } });
    const d = { configured: true, dirty: false, written: 1, listMissing: false };
    expect(scheduleBlocker({ ...d, testOn: true, reach: known(300) })).toBe("tooSmall");
    expect(scheduleBlocker({ ...d, testOn: true, reach: known(1000) })).toBeNull();
    expect(scheduleBlocker({ ...d, testOn: true, reach: { state: "counting" } })).toBeNull();
    expect(scheduleBlocker({ ...d, reach: known(300) })).toBeNull();
    expect(scheduleBlocker({ ...d, listMissing: true, testOn: true, reach: known(300) })).toBe("listGone");
  });

  it("offers every wait the API accepts", () => {
    expect(TEST_WAITS).toEqual(Array.from({ length: 24 }, (_, i) => i + 1));
  });

  it("counts again when the test's share changes", () => {
    const f = mailingToForm(mailing);
    expect(audienceKey({ ...f, test_on: true })).not.toBe(audienceKey(f));
    expect(audienceKey({ ...f, test_on: true, test_share: "10" })).not.toBe(audienceKey({ ...f, test_on: true }));
    expect(audienceKey({ ...f, test_share: "10" })).toBe(audienceKey(f));
  });

  it("words a too-small audience and a winner that can't be chosen", () => {
    expect(mailProblem("send", "audience_too_small")).toBe("tooSmall");
    expect(mailProblem("winner", "conflict")).toBe("cannotChoose");
    expect(mailProblem("winner", "permission_denied")).toBeNull();
  });
});
