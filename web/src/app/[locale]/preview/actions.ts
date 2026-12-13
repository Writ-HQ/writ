"use server";

import type { ActionResult } from "@/lib/actions/result";

// The preview's stand-ins for the app's server actions: its screens are
// pictures with fictional data, so nothing they offer may change anything.
// Each refuses, whoever calls it.

const refuse = async (): Promise<ActionResult> => ({ ok: false, error: "failed" });

export async function previewAddTask(locale: string, body: unknown): Promise<ActionResult> {
  void locale;
  void body;
  return refuse();
}

export async function previewChangeTask(locale: string, taskId: string, body: unknown): Promise<ActionResult> {
  void locale;
  void taskId;
  void body;
  return refuse();
}

export async function previewDeleteTask(locale: string, taskId: string): Promise<ActionResult> {
  void locale;
  void taskId;
  return refuse();
}

export async function previewSearchPeople(locale: string, input: { query: string }): Promise<ActionResult<{ rows: never[]; nextCursor: null }>> {
  void locale;
  void input;
  return { ok: false, error: "failed" };
}
