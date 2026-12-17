import { readFileSync } from "node:fs";
import { join } from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { LOGOUT_ROUTE } from "../../lib/auth/paths";
import { HOLD_MS, HoldToSignOut } from "./hold-to-sign-out";

describe("HoldToSignOut", () => {
  const html = renderToStaticMarkup(<HoldToSignOut locale="fr" label={fr.App.signOut.hold} />);

  it("posts the sign-out form, but only from a hold, never a click", () => {
    expect(html).toContain('method="post"');
    expect(html).toContain(`action="${LOGOUT_ROUTE}"`);
    expect(html).toContain('name="locale" value="fr"');
    // A plain button: a click or a tap alone does not send the form.
    expect(html).toContain('type="button"');
    expect(html).not.toContain('type="submit"');
    expect(HOLD_MS).toBeGreaterThanOrEqual(800);
    const source = readFileSync(join(__dirname, "hold-to-sign-out.tsx"), "utf8");
    expect(source).toContain("requestSubmit()");
  });

  it("says to hold it, in each language", () => {
    expect(html).toContain("Maintenez pour vous déconnecter");
    expect(en.App.signOut.hold).toBe("Hold to sign out");
  });
});

describe("the sign-out dialog", () => {
  const dialog = readFileSync(join(__dirname, "sign-out-dialog.tsx"), "utf8");

  it("has the one hold button and no other", () => {
    expect(dialog).toContain("<HoldToSignOut");
    expect(dialog).not.toContain("<Button");
    expect(dialog).not.toContain("<SignOutForm");
    expect(en.App.signOut).not.toHaveProperty("cancel");
    expect(en.App.signOut).not.toHaveProperty("confirm");
  });
});
