import type { components } from "@/lib/api/schema.gen";

// Writ's AI assistants (decision 0094), in the order the API lists them.

export type AssistantKind = components["schemas"]["AssistantKind"];
export type Assistant = components["schemas"]["Assistant"];

export const assistantKinds = ["compliance_check", "intake", "briefing", "case_agent", "ask"] as const satisfies readonly AssistantKind[];

export function isAssistantKind(value: unknown): value is AssistantKind {
  return typeof value === "string" && (assistantKinds as readonly string[]).includes(value);
}

/** What the switch shows: on, off, or not available to turn on. */
export function assistantState(a: Assistant): "on" | "off" | "unavailable" {
  if (a.enabled) return "on";
  return a.available ? "off" : "unavailable";
}
