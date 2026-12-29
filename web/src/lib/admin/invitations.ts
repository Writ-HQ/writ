import { z } from "zod";

import type { components } from "../api/schema.gen";

// Invitations to Writ itself (decision 0105), on the admin panel.

export type WritInvitation = components["schemas"]["AdminInvitation"];

const invitation = z.object({ email: z.string().trim().max(320).email(), language: z.enum(["en", "fr"]) });

/** What the invite form sent, or null when it is not an address and a language. */
export function parseWritInvitation(input: unknown): components["schemas"]["AdminInvitationCreate"] | null {
  const parsed = invitation.safeParse(input);
  return parsed.success ? parsed.data : null;
}

export const isUuid = (v: string) => /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v);

/**
 * The one word that says where an invitation stands: for an open one, how
 * its email went; otherwise how it ended.
 */
export function invitationState(i: Pick<WritInvitation, "status" | "email_status">) {
  return i.status === "open" ? i.email_status : i.status;
}
