"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input, Select } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { relationshipRoles, type Relationship, type RelationshipRole } from "@/lib/organisations/organisations";
import { displayPhone, fullName, type PersonRow } from "@/lib/people/people";

type Search = (locale: string, input: { query: string }) => Promise<ActionResult<{ rows: PersonRow[]; nextCursor: string | null }>>;
type Add = (locale: string, personId: string, otherId: string, role: string) => Promise<ActionResult>;
type Remove = (locale: string, personId: string, relationshipId: string) => Promise<ActionResult>;

/** The people this person is related to, each with what they are to this person. */
export function RelationshipsPanel({
  personId,
  relationships,
  canWrite,
  search,
  add,
  remove,
}: {
  personId: string;
  relationships: Relationship[] | null;
  canWrite: boolean;
  search: Search;
  add: Add;
  remove: Remove;
}) {
  const t = useTranslations("App.person.relationships");
  const locale = useLocale();
  const [adding, setAdding] = useState(false);
  const removing = useAction(remove);
  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      {relationships === null ? (
        <p className="text-muted">{t("loadError")}</p>
      ) : relationships.length === 0 ? (
        <p className="text-muted">{t("none")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {relationships.map((r) => {
            const name = fullName(r.person) ?? t("unnamed");
            return (
              <li key={r.id} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
                <div className="min-w-0 flex-1">
                  <Link href={`/app/contacts/${r.person.id}`} className="underline-offset-2 hover:underline">
                    {name}
                  </Link>
                  <span className="text-muted"> · {t(`roles.${r.role}`)}</span>
                </div>
                {canWrite && (
                  <Button size="sm" variant="ghost" pending={removing.pending} onClick={() => void removing.run([locale, personId, r.id], t("removed"))} aria-label={t("removeLabel", { name })}>
                    {t("remove")}
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {canWrite && (
        <div>
          <Button size="sm" onClick={() => setAdding(true)}>
            {t("add")}
          </Button>
        </div>
      )}
      <Dialog open={adding} onOpenChange={setAdding} title={t("addTitle")} description={t("addBody")} className="max-w-lg">
        {adding && <AddRelationship personId={personId} search={search} add={add} onDone={() => setAdding(false)} />}
      </Dialog>
    </div>
  );
}

function AddRelationship({ personId, search, add, onDone }: { personId: string; search: Search; add: Add; onDone: () => void }) {
  const t = useTranslations("App.person.relationships");
  const locale = useLocale();
  const find = useAction(search);
  const save = useAction(add);
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<PersonRow[] | null>(null);
  const [chosen, setChosen] = useState<PersonRow | null>(null);
  const [role, setRole] = useState<RelationshipRole>("partner");

  if (chosen) {
    const name = fullName(chosen) ?? t("unnamed");
    return (
      <form
        className="flex flex-col gap-4"
        onSubmit={async (e) => {
          e.preventDefault();
          const result = await save.run([locale, personId, chosen.id, role], t("added"), { conflict: t("already") });
          if (result.ok) onDone();
        }}
      >
        <Field label={t("roleLabel", { name })}>
          {(p) => (
            <Select {...p} value={role} onChange={(e) => setRole(e.target.value as RelationshipRole)}>
              {relationshipRoles.map((r) => (
                <option key={r} value={r}>
                  {t(`roles.${r}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <div className="flex justify-end gap-2">
          <Button onClick={() => setChosen(null)}>{t("back")}</Button>
          <Button type="submit" variant="primary" pending={save.pending}>
            {t("save")}
          </Button>
        </div>
      </form>
    );
  }
  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      <form
        role="search"
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (query.trim()) void find.run([locale, { query: query.trim() }]).then((r) => r.ok && setFound(r.data.rows.filter((p) => p.id !== personId)));
        }}
      >
        <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} maxLength={200} placeholder={t("searchPlaceholder")} aria-label={t("searchLabel")} autoComplete="off" />
        <Button type="submit" pending={find.pending}>
          {t("search")}
        </Button>
      </form>
      {found !== null &&
        (found.length === 0 ? (
          <p className="text-muted">{t("noMatches")}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-line">
            {found.map((p) => (
              <li key={p.id}>
                <button type="button" onClick={() => setChosen(p)} className="flex w-full flex-wrap items-baseline gap-x-3 py-2 text-left hover:text-accent-deep">
                  <span className="font-medium">{fullName(p) ?? t("unnamed")}</span>
                  <span className="text-[12.5px] text-muted">{[p.email, p.phone && displayPhone(p.phone), p.city].filter(Boolean).join(" · ")}</span>
                </button>
              </li>
            ))}
          </ul>
        ))}
    </div>
  );
}
