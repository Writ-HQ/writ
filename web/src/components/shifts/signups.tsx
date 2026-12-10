"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Link, useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { fullName } from "@/lib/people/people";
import { nextStatuses, type Shift, type Signup, type SignupStatus } from "@/lib/shifts/shifts";

import { useLength } from "./hooks";
import { SignupPill } from "./shifts-table";

type SetStatus = (locale: string, shiftId: string, signupId: string, to: unknown) => Promise<ActionResult>;

/**
 * Everyone on a shift, cancelled places too, in the order they signed up,
 * with what can be done with each place: cancel it, take it up again, or
 * mark it attended (which logs the shift's hours) or a no-show once the
 * shift has started. `now` is when the page was made, so the buttons match
 * what the server saw.
 */
export function Signups({ shift, signups, now, canWrite, setStatus }: { shift: Shift; signups: Signup[]; now: string; canWrite: boolean; setStatus: SetStatus }) {
  const t = useTranslations("App.shifts.signups");
  const format = useFormatter();
  const length = useLength();
  const at = new Date(now);
  if (signups.length === 0) return <p className="text-[13.5px] text-muted">{t("none")}</p>;
  return (
    <ul role="list" className="flex flex-col divide-y divide-line text-[13.5px]">
      {signups.map((s) => (
        <li key={s.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5 first:pt-0 last:pb-0">
          <div className="min-w-0 flex-1">
            <p className="flex flex-wrap items-center gap-2">
              {s.person.deleted ? (
                <span className="text-muted">{t("deletedPerson")}</span>
              ) : (
                <Link href={`/app/contacts/${s.person.id}`} className="font-medium underline-offset-2 hover:underline">
                  {fullName(s.person) ?? t("unnamed")}
                </Link>
              )}
              <SignupPill status={s.status} />
              {s.minutes !== null && <span className="text-[12.5px] text-muted">{length(s.minutes)}</span>}
              {s.hours_id && canWrite && !s.person.deleted && (
                <Link href={`/app/contacts/${s.person.id}/volunteer-hours`} className="text-[12.5px] text-muted underline-offset-2 hover:text-ink hover:underline">
                  {t("changeHours")}
                </Link>
              )}
            </p>
            <p className="text-[12.5px] text-muted">
              {s.source === "public"
                ? t("fromPage", { date: format.dateTime(new Date(s.created_at), { dateStyle: "medium" }) })
                : t("byTeam", { name: s.signed_up_by?.display_name || t("formerMember"), date: format.dateTime(new Date(s.created_at), { dateStyle: "medium" }) })}
            </p>
          </div>
          {canWrite && !s.person.deleted && <PlaceButtons shiftId={shift.id} signup={s} options={nextStatuses(s.status, shift, at)} setStatus={setStatus} />}
        </li>
      ))}
    </ul>
  );
}

function PlaceButtons({ shiftId, signup, options, setStatus }: { shiftId: string; signup: Signup; options: SignupStatus[]; setStatus: SetStatus }) {
  const t = useTranslations("App.shifts.signups");
  const locale = useLocale();
  const run = useAction(setStatus);
  const [doing, setDoing] = useState<SignupStatus | null>(null);
  const name = fullName(signup.person) ?? t("unnamed");
  return (
    <div className="flex flex-wrap gap-1.5">
      {options.map((to) => {
        // Back to signed up from came or didn't come takes the mark away; from cancelled it signs them up again.
        const word = to === "confirmed" && signup.status !== "cancelled" ? "unmark" : to;
        return (
          <Button
            key={to}
            size="sm"
            variant={to === "attended" ? "primary" : "secondary"}
            pending={run.pending && doing === to}
            disabled={run.pending}
            aria-label={t(`toLabel.${word}`, { name })}
            onClick={async () => {
              setDoing(to);
              await run.run([locale, shiftId, signup.id, to], t(`toDone.${word}`), { conflict: t("cannot"), shift_full: t("fullNow") });
              setDoing(null);
            }}
          >
            {t(`to.${word}`)}
          </Button>
        );
      })}
    </div>
  );
}

/**
 * Signing up the person chosen with the search: a confirmation, since the
 * search link only names them.
 */
export function SignUpChosen({ shiftId, personId, name, signUp }: { shiftId: string; personId: string; name: string; signUp: (locale: string, shiftId: string, personId: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.shifts.signups");
  const locale = useLocale();
  const router = useRouter();
  const run = useAction(signUp);
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 text-[13.5px]">
      <p>{t("chosen", { name })}</p>
      <div className="flex gap-2">
        <Button onClick={() => router.replace(`/app/shifts/${shiftId}`)}>{t("notThem")}</Button>
        <Button
          variant="primary"
          pending={run.pending}
          onClick={async () => {
            const got = await run.run([locale, shiftId, personId], t("added", { name }), { conflict: t("cannotAdd") });
            if (got.ok) router.replace(`/app/shifts/${shiftId}`);
          }}
        >
          {t("add")}
        </Button>
      </div>
    </div>
  );
}
