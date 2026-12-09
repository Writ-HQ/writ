import type { components } from "../api/schema.gen";
import type { FieldProblem } from "../actions/result";
import { DEFAULT_TIME_ZONE, isTimeZone, type TimeZone } from "./time-zone";

// Creating a workspace (POST /v1/tenants): its name, its kind, which can
// never change, and its clock, which owners and admins can change later in
// Settings (decision 0030).

export type WorkspaceKind = components["schemas"]["TenantKind"];

/** The kinds, in the order the form offers them. create.test.ts checks this is the API's list. */
export const workspaceKinds = ["office", "campaign", "advocacy", "charity", "business"] as const satisfies readonly WorkspaceKind[];

/** The API's limit, in characters after trimming. */
export const MAX_WORKSPACE_NAME = 200;

export type NewWorkspaceBody = { name: string; kind: WorkspaceKind; time_zone: TimeZone };

export type NewWorkspaceValues = { name?: unknown; kind?: unknown; timeZone?: unknown };

/**
 * The request body for what the form sent, or each field's problem. A zone
 * left empty is Eastern time, as the API would choose; any other value
 * must be one of Canada's zones.
 */
export function parseNewWorkspace(
  values: NewWorkspaceValues | null | undefined,
): { ok: true; body: NewWorkspaceBody } | { ok: false; fields: Record<string, FieldProblem> } {
  const fields: Record<string, FieldProblem> = {};
  const name = typeof values?.name === "string" ? values.name.trim() : "";
  if (!name) fields.name = "required";
  // Characters, as the API counts them, not UTF-16 units.
  else if ([...name].length > MAX_WORKSPACE_NAME) fields.name = "invalid";

  const kind = values?.kind;
  if (kind === undefined || kind === null || kind === "") fields.kind = "required";
  else if (!(workspaceKinds as readonly unknown[]).includes(kind)) fields.kind = "invalid";

  const zone = values?.timeZone === undefined || values.timeZone === null || values.timeZone === "" ? DEFAULT_TIME_ZONE : values.timeZone;
  if (!isTimeZone(zone)) fields.time_zone = "invalid";

  if (Object.keys(fields).length) return { ok: false, fields };
  return { ok: true, body: { name, kind: kind as WorkspaceKind, time_zone: zone as TimeZone } };
}
