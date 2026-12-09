"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Input } from "@/components/app/field";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { MAX_ROLE, type Organisation, type PersonOrganisation } from "@/lib/organisations/organisations";

type Search = (locale: string, query: string) => Promise<ActionResult<Organisation[]>>;
type Link_ = (locale: string, personId: string, organisationId: string, role: string) => Promise<ActionResult>;
type Unlink = (locale: string, personId: string, linkId: string) => Promise<ActionResult>;

/** The organisations a person is linked to, with their role at each. */
export function OrganisationsPanel({
  personId,
  links,
  canWrite,
  search,
  link,
  unlink,
}: {
  personId: string;
  links: PersonOrganisation[] | null;
  canWrite: boolean;
  search: Search;
  link: Link_;
  unlink: Unlink;
}) {
  const t = useTranslations("App.person.organisations");
  const locale = useLocale();
  const [adding, setAdding] = useState(false);
  const remove = useAction(unlink);
  return (
    <div className="flex flex-col gap-3 text-[13.5px]">
      {links === null ? (
        <p className="text-muted">{t("loadError")}</p>
      ) : links.length === 0 ? (
        <p className="text-muted">{t("none")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {links.map((l) => (
            <li key={l.id} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
              <div className="min-w-0 flex-1">
                <Link href={`/app/contacts/organisations/${l.organisation_id}`} className="underline-offset-2 hover:underline">
                  {l.organisation_name}
                </Link>
                {l.role && <span className="text-muted"> · {l.role}</span>}
              </div>
              {canWrite && (
                <Button size="sm" variant="ghost" pending={remove.pending} onClick={() => void remove.run([locale, personId, l.id], t("unlinked"))} aria-label={t("unlinkLabel", { name: l.organisation_name })}>
                  {t("unlink")}
                </Button>
              )}
            </li>
          ))}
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
        {adding && <AddLink personId={personId} search={search} link={link} onDone={() => setAdding(false)} />}
      </Dialog>
    </div>
  );
}

function AddLink({ personId, search, link, onDone }: { personId: string; search: Search; link: Link_; onDone: () => void }) {
  const t = useTranslations("App.person.organisations");
  const locale = useLocale();
  const find = useAction(search);
  const save = useAction(link);
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<Organisation[] | null>(null);
  const [chosen, setChosen] = useState<Organisation | null>(null);
  const [role, setRole] = useState("");

  if (chosen) {
    return (
      <form
        className="flex flex-col gap-4"
        onSubmit={async (e) => {
          e.preventDefault();
          const result = await save.run([locale, personId, chosen.id, role], t("linked"), { conflict: t("alreadyLinked") });
          if (result.ok) onDone();
        }}
      >
        <p>
          <span className="text-muted">{t("chosen")}</span> <span className="font-medium">{chosen.name}</span>
        </p>
        <Field label={t("role")} hint={t("roleHint")}>
          {(p) => <Input {...p} value={role} onChange={(e) => setRole(e.target.value)} maxLength={MAX_ROLE} autoComplete="off" />}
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
          if (query.trim()) void find.run([locale, query.trim()]).then((r) => r.ok && setFound(r.data));
        }}
      >
        <Input type="search" value={query} onChange={(e) => setQuery(e.target.value)} maxLength={200} placeholder={t("searchPlaceholder")} aria-label={t("searchLabel")} autoComplete="off" />
        <Button type="submit" pending={find.pending}>
          {t("search")}
        </Button>
      </form>
      {found !== null &&
        (found.length === 0 ? (
          <p className="text-muted">
            {t("noMatches")}{" "}
            <Link href="/app/contacts/organisations/new" className="font-medium text-ink underline-offset-2 hover:underline">
              {t("addOrganisation")}
            </Link>
          </p>
        ) : (
          <ul className="flex flex-col divide-y divide-line">
            {found.map((o) => (
              <li key={o.id}>
                <button type="button" onClick={() => setChosen(o)} className="w-full py-2 text-left font-medium hover:text-accent-deep">
                  {o.name}
                </button>
              </li>
            ))}
          </ul>
        ))}
    </div>
  );
}
