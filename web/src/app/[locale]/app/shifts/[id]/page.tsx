import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { PersonPicker } from "@/components/app/person-picker";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { ShiftActions, ShiftLinks } from "@/components/shifts/shift-actions";
import { Signups, SignUpChosen } from "@/components/shifts/signups";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { fullName } from "@/lib/people/people";
import { orProblem } from "@/lib/people/server";
import { inLanguage, isOver, placesLeft, shiftTimes, shiftTitle, skillName } from "@/lib/shifts/shifts";
import { hasShifts, loadSignups, loadSkills } from "@/lib/shifts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";
import { isId } from "@/lib/workspace/workspace";

import { searchPeople } from "../../contacts/actions";
import { deleteShift, setSignupStatus, signUp, updateShift } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }>; searchParams: Promise<{ add?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.shifts");
  return { title: `${t("metaTitle")} — Writ` };
}

// Read outside the component: the time is taken once per request, and lint
// keeps impure calls such as new Date() out of the render itself.
const rightNow = () => new Date();

// One shift: when and where, the skills it wants, its page's links when
// public, and everyone on it, with signing people up and marking their
// places.
export default async function ShiftPage({ params, searchParams }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasShifts(ws)) notFound();
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.shifts");
  if (!can(role, "shift.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/shifts/{shift_id}", { params: { path: { tenant_id: ws.current.id, shift_id: id } } }));
  if (!got.ok && got.status === 404) notFound();
  const shift = orProblem(got, ctx);
  if (!shift) throw new Error("shift: could not be loaded");

  const now = rightNow();
  const write = can(role, "shift.write");
  const open = write && !isOver(shift, now) && can(role, "person.read");
  const { add } = await searchParams;
  const addId = open && typeof add === "string" && isId(add) ? add : null;
  const [skills, signups, chosen] = await Promise.all([
    loadSkills(ctx),
    loadSignups(ctx, id),
    addId ? callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ws.current.id, person_id: addId } } })) : null,
  ]);
  const format = await getFormatter();
  const zone = ws.current.timeZone;
  const description = inLanguage({ en: shift.description_en || null, fr: shift.description_fr || null }, locale);
  const wanted = (skills ?? []).filter((s) => shift.skill_ids.includes(s.id)).map((s) => skillName(s, locale));

  return (
    <div>
      <Link href="/app/shifts" className="text-[14.5px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-[26px] font-semibold tracking-[-0.02em]">{shiftTitle(shift, locale)}</h1>
          <p className="mt-1 text-[15.5px] text-muted">{shiftTimes(format, shift, zone)}</p>
        </div>
        <ShiftActions
          shift={shift}
          skills={skills ?? []}
          timeZone={zone}
          today={todayIn(zone)}
          can={{ edit: write && skills !== null, remove: can(role, "shift.manage") }}
          actions={{ update: updateShift, remove: deleteShift }}
        />
      </div>

      <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)]">
        <div className="flex flex-col gap-5">
          <Card title={t("details")}>
            <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)] gap-x-4 gap-y-2 text-[15px]">
              <dt className="text-muted">{t("place")}</dt>
              <dd>{shift.place || t("noPlace")}</dd>
              <dt className="text-muted">{t("places")}</dt>
              <dd className="tabular-nums">{t("table.taken", { taken: shift.taken, spots: shift.spots })}</dd>
              <dt className="text-muted">{t("skillsWanted")}</dt>
              <dd>{wanted.length ? wanted.join(", ") : t("noSkills")}</dd>
              <dt className="text-muted">{t("page")}</dt>
              <dd>{shift.public ? t("pageOpen") : t("pageClosed")}</dd>
            </dl>
            {description && <p className="mt-4 text-[15px] leading-[1.55] whitespace-pre-line text-ink/85">{description}</p>}
          </Card>
          {shift.public && (
            <Card title={t("links")} hint={t("linksHint")}>
              <ShiftLinks shiftKey={shift.public_key} />
            </Card>
          )}
        </div>
        <Card title={t("signups.title")} hint={t("signups.hint")}>
          <div className="flex flex-col gap-5">
            {open &&
              (chosen?.ok ? (
                <SignUpChosen shiftId={shift.id} personId={chosen.data.id} name={fullName(chosen.data) ?? t("signups.unnamed")} signUp={signUp} />
              ) : placesLeft(shift) > 0 ? (
                <div className="flex flex-col gap-2">
                  <p className="text-[14.5px] font-medium text-ink/80">{t("signups.find")}</p>
                  {chosen && <p className="text-[14.5px] text-bad">{t("signups.personGone")}</p>}
                  <PersonPicker search={searchPeople} hrefPrefix={`/app/shifts/${shift.id}?add=`} />
                </div>
              ) : (
                <p className="text-[15px] text-muted">{t("signups.full")}</p>
              ))}
            {signups === null ? (
              <LoadError title={t("signups.loadError")} body={t("loadErrorBody")} />
            ) : (
              <Signups shift={shift} signups={signups} now={now.toISOString()} canWrite={write} setStatus={setSignupStatus} />
            )}
          </div>
        </Card>
      </div>
    </div>
  );
}
