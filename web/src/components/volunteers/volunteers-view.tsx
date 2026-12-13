"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import { Field, Select } from "@/components/app/field";
import { EmptyState } from "@/components/app/states";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { listsFor, listsNotFor, type AssignableList, type Volunteer } from "@/lib/volunteers/volunteers";

type SetListAccess = (locale: string, listId: string, userId: string, assign: boolean) => Promise<ActionResult>;
export type VolunteerInvitation = { id: string; email: string; expires_at: string };

/**
 * The workspace's volunteers, each with the lists they may work on. Who
 * may give or take away a list (list.manage) sees the buttons; the API
 * checks again.
 */
export function VolunteersView({
  volunteers,
  lists,
  invited,
  canAssign,
  canInvite,
  setListAccess,
}: {
  volunteers: Volunteer[];
  lists: AssignableList[];
  /** Open invitations to join as a volunteer; empty unless the role manages the team. */
  invited: VolunteerInvitation[];
  canAssign: boolean;
  canInvite: boolean;
  setListAccess: SetListAccess;
}) {
  const t = useTranslations("App.volunteers");
  return (
    <div className="mt-8 flex flex-col gap-6">
      <WhatTheySee />
      {volunteers.length === 0 ? (
        <EmptyState title={t("emptyTitle")} body={canInvite ? t("emptyBodyInvite") : t("emptyBody")} />
      ) : (
        <section aria-labelledby="volunteers-heading">
          <h2 id="volunteers-heading" className="text-[17px] font-semibold tracking-[-0.01em]">
            {t("listTitle", { count: volunteers.length })}
          </h2>
          {canAssign && lists.length === 0 && (
            <p className="mt-1 text-[15px] text-muted">
              {t("noListsYet")}{" "}
              <Link href="/app/contacts/lists/new" className="font-medium text-ink underline-offset-2 hover:underline">
                {t("makeList")}
              </Link>
            </p>
          )}
          <ul className="mt-3 flex flex-col gap-3">
            {volunteers.map((v) => (
              <VolunteerCard key={v.id} volunteer={v} lists={lists} canAssign={canAssign} setListAccess={setListAccess} />
            ))}
          </ul>
        </section>
      )}
      {invited.length > 0 && <Invited invited={invited} />}
    </div>
  );
}

function WhatTheySee() {
  const t = useTranslations("App.volunteers");
  return (
    <section aria-labelledby="volunteers-see" className="rounded-[20px] bg-white px-5 py-4 ring-1 ring-line">
      <h2 id="volunteers-see" className="text-[16.5px] font-semibold tracking-[-0.01em]">
        {t("seeTitle")}
      </h2>
      <dl className="mt-2 grid gap-3 text-[15.5px] leading-[1.55] sm:grid-cols-2">
        <div>
          <dt className="font-medium">{t("canTitle")}</dt>
          <dd className="text-muted">{t("canBody")}</dd>
        </div>
        <div>
          <dt className="font-medium">{t("cannotTitle")}</dt>
          <dd className="text-muted">{t("cannotBody")}</dd>
        </div>
      </dl>
    </section>
  );
}

function nameOf(v: Volunteer, unnamed: string): string {
  return v.display_name || v.email || unnamed;
}

function VolunteerCard({ volunteer, lists, canAssign, setListAccess }: { volunteer: Volunteer; lists: AssignableList[]; canAssign: boolean; setListAccess: SetListAccess }) {
  const t = useTranslations("App.volunteers");
  const format = useFormatter();
  const name = nameOf(volunteer, t("unnamed"));
  const theirs = listsFor(volunteer.user_id, lists);
  const others = listsNotFor(volunteer.user_id, lists);
  return (
    <li className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-[16px] font-semibold tracking-[-0.01em]">{name}</p>
          {volunteer.display_name && volunteer.email && <p className="text-[15px] text-muted">{volunteer.email}</p>}
          <p className="text-[14.5px] text-faint">{t("joined", { date: format.dateTime(new Date(volunteer.created_at), { dateStyle: "medium" }) })}</p>
        </div>
        {canAssign && others.length > 0 && <GiveList volunteer={volunteer} name={name} options={others} setListAccess={setListAccess} />}
      </div>
      <h3 className="mt-4 text-[14.5px] font-medium text-muted">{t("theirLists")}</h3>
      {theirs.length === 0 ? (
        <p className="mt-1 text-[15.5px]">{t("noLists", { name })}</p>
      ) : (
        <ul className="mt-2 flex flex-wrap gap-2" aria-label={t("listsOf", { name })}>
          {theirs.map((l) => (
            <ListChip key={l.id} list={l} volunteer={volunteer} name={name} canAssign={canAssign} setListAccess={setListAccess} />
          ))}
        </ul>
      )}
    </li>
  );
}

/** One assigned list: a link to its people, and a way to take it away (with undo). */
function ListChip({ list, volunteer, name, canAssign, setListAccess }: { list: AssignableList; volunteer: Volunteer; name: string; canAssign: boolean; setListAccess: SetListAccess }) {
  const t = useTranslations("App.volunteers");
  const locale = useLocale();
  const take = useAction(setListAccess);
  const give = useAction(setListAccess);
  const takeAway = async () => {
    const result = await take.run([locale, list.id, volunteer.user_id, false]);
    if (!result.ok) return;
    toast.success(t("takenAway", { name, list: list.name }), {
      duration: 10_000,
      action: { label: t("undo"), onClick: () => void give.run([locale, list.id, volunteer.user_id, true], t("given", { name, list: list.name })) },
    });
  };
  return (
    <li className="flex items-center rounded-full bg-panel ring-1 ring-line">
      <Link href={`/app/contacts?list=${list.id}`} className="py-1.5 pr-2 pl-3.5 text-[15.5px] font-medium underline-offset-2 hover:underline">
        {list.name}
      </Link>
      {canAssign && (
        <button
          type="button"
          onClick={() => void takeAway()}
          disabled={take.pending}
          aria-label={t("takeAwayLabel", { name, list: list.name })}
          className="mr-1 flex size-7 items-center justify-center rounded-full text-muted hover:bg-ink/[0.06] hover:text-ink disabled:opacity-50"
        >
          <svg className="size-3.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" aria-hidden="true">
            <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
          </svg>
        </button>
      )}
    </li>
  );
}

/** Giving a volunteer a list, saying plainly what they will then see. */
function GiveList({ volunteer, name, options, setListAccess }: { volunteer: Volunteer; name: string; options: AssignableList[]; setListAccess: SetListAccess }) {
  const t = useTranslations("App.volunteers");
  const tc = useTranslations("App.common");
  const locale = useLocale();
  const [open, setOpen] = useState(false);
  const [listId, setListId] = useState(options[0]?.id ?? "");
  const { run, pending } = useAction(setListAccess);
  const chosen = options.find((l) => l.id === listId) ?? options[0];
  const openDialog = () => {
    setListId(options[0]?.id ?? "");
    setOpen(true);
  };
  const submit = async () => {
    if (!chosen) return;
    const result = await run([locale, chosen.id, volunteer.user_id, true], t("given", { name, list: chosen.name }));
    if (result.ok) setOpen(false);
  };
  return (
    <>
      <Button onClick={openDialog}>{t("give")}</Button>
      <Dialog open={open} onOpenChange={(o) => !pending && setOpen(o)} title={t("giveTitle", { name })}>
        <div className="flex flex-col gap-4">
          <Field label={t("whichList")}>
            {(ids) => (
              <Select {...ids} value={chosen?.id ?? ""} onChange={(e) => setListId(e.target.value)}>
                {options.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          {chosen && (
            <p className="rounded-xl bg-panel px-4 py-3 text-[15.5px] leading-[1.55]" aria-live="polite">
              {t("givePreview", { name, list: chosen.name })}
            </p>
          )}
          <div className="mt-2 flex justify-end gap-2">
            <Button onClick={() => setOpen(false)} disabled={pending}>
              {tc("cancel")}
            </Button>
            <Button variant="primary" pending={pending} onClick={() => void submit()} disabled={!chosen}>
              {t("giveConfirm")}
            </Button>
          </div>
        </div>
      </Dialog>
    </>
  );
}

function Invited({ invited }: { invited: VolunteerInvitation[] }) {
  const t = useTranslations("App.volunteers");
  const format = useFormatter();
  return (
    <section aria-labelledby="volunteers-invited">
      <h2 id="volunteers-invited" className="text-[16.5px] font-semibold tracking-[-0.01em]">
        {t("invitedTitle")}
      </h2>
      <p className="mt-0.5 text-[15px] text-muted">{t("invitedBody")}</p>
      <ul className="mt-3 divide-y divide-line rounded-[20px] bg-white ring-1 ring-line">
        {invited.map((i) => (
          <li key={i.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[15px]">
            <span className="min-w-0 flex-1 truncate font-medium">{i.email}</span>
            <span className="text-muted">{t("expires", { date: format.dateTime(new Date(i.expires_at), { dateStyle: "medium" }) })}</span>
          </li>
        ))}
      </ul>
      <p className="mt-2 text-[14.5px] text-muted">
        <Link href="/app/settings" className="font-medium text-accent underline-offset-2 hover:underline">
          {t("manageInvitations")}
        </Link>
      </p>
    </section>
  );
}
