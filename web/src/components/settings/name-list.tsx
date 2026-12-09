"use client";

import { useLocale } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Input } from "@/components/app/field";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";

/** What a NameList says, already in the reader's language. */
export type NameListWords = {
  empty: string;
  rename: string;
  renameLabel: (name: string) => string;
  save: string;
  cancel: string;
  remove: string;
  removeTitle: (name: string) => string;
  removeBody: string;
  renamed: string;
  removed: string;
  /** A 409: the name is already in use. */
  conflict: string;
  add?: string;
  addLabel?: string;
  added?: string;
};

/**
 * A workspace's named things (tags, case topics): each can be renamed in
 * place or deleted after a second thought, and, given `create`, new ones
 * added at the foot.
 */
export function NameList({
  items,
  max,
  words,
  rename,
  remove,
  create,
}: {
  items: { id: string; name: string }[];
  /** The longest name the API takes. */
  max: number;
  words: NameListWords;
  rename: (locale: string, id: string, name: string) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
  create?: (locale: string, name: string) => Promise<ActionResult>;
}) {
  const locale = useLocale();
  const doRename = useAction(rename);
  const doRemove = useAction(remove);
  const doCreate = useAction(create ?? (async () => ({ ok: true, data: null })));
  const [editing, setEditing] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [fresh, setFresh] = useState("");
  const conflict = { conflict: words.conflict };

  return (
    <div className="flex flex-col gap-4">
      {items.length === 0 ? (
        <p className="text-[13.5px] text-muted">{words.empty}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line rounded-xl ring-1 ring-line">
          {items.map((it) =>
            editing === it.id ? (
              <li key={it.id} className="px-3 py-2">
                <form
                  className="flex flex-wrap items-center gap-2"
                  onSubmit={(e) => {
                    e.preventDefault();
                    const name = draft.trim();
                    if (!name || name === it.name) return setEditing(null);
                    void doRename.run([locale, it.id, name], words.renamed, conflict).then((r) => r.ok && setEditing(null));
                  }}
                >
                  <Input
                    autoFocus
                    value={draft}
                    onChange={(e) => setDraft(e.target.value)}
                    onKeyDown={(e) => e.key === "Escape" && setEditing(null)}
                    maxLength={max}
                    aria-label={words.renameLabel(it.name)}
                    className="min-w-0 flex-1"
                  />
                  <Button type="submit" variant="primary" size="sm" pending={doRename.pending}>
                    {words.save}
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setEditing(null)}>
                    {words.cancel}
                  </Button>
                </form>
              </li>
            ) : (
              <li key={it.id} className="flex items-center justify-between gap-3 px-3 py-2 text-[13.5px]">
                <span className="min-w-0 truncate">{it.name}</span>
                <span className="flex shrink-0 gap-1">
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setDraft(it.name);
                      setEditing(it.id);
                    }}
                  >
                    {words.rename}
                  </Button>
                  <ConfirmButton
                    variant="danger-ghost"
                    title={words.removeTitle(it.name)}
                    description={words.removeBody}
                    confirmLabel={words.remove}
                    danger
                    onConfirm={async () => (await doRemove.run([locale, it.id], words.removed)).ok}
                  >
                    {words.remove}
                  </ConfirmButton>
                </span>
              </li>
            ),
          )}
        </ul>
      )}
      {create && words.add && words.addLabel && (
        <form
          className="flex max-w-md gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            const name = fresh.trim();
            if (!name) return;
            void doCreate.run([locale, name], words.added, conflict).then((r) => r.ok && setFresh(""));
          }}
        >
          <Input value={fresh} onChange={(e) => setFresh(e.target.value)} maxLength={max} placeholder={words.addLabel} aria-label={words.addLabel} />
          <Button type="submit" pending={doCreate.pending}>
            {words.add}
          </Button>
        </form>
      )}
    </div>
  );
}
