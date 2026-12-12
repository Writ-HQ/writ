"use client";

import { useFormatter, useTranslations } from "next-intl";

import type { components } from "@/lib/api/schema.gen";
import { publicApi } from "@/lib/public-api";
import { eventTimes } from "@/lib/events/events";
import { shiftTimes } from "@/lib/shifts/shifts";

import { type LinkInfo, LinkAction } from "./link-action";
import { Notice, PublicPage } from "./public-page";

type SignupConfirmation = components["schemas"]["SignupConfirmation"];
type ShiftSignupConfirmation = components["schemas"]["ShiftSignupConfirmation"];
type Unsubscription = components["schemas"]["Unsubscription"];
type PetitionConfirmation = components["schemas"]["PetitionSignatureConfirmation"];
type EventConfirmation = components["schemas"]["EventRsvpConfirmation"];

const noApi = { status: 0 };

const fromConfirmation = (c?: SignupConfirmation): LinkInfo | undefined =>
  c && { organisation: c.organisation_name, title: c.title, thanks: c.thanks, done: c.confirmed };

// A shift's confirmation link also says when and where the shift is.
type ShiftLinkInfo = LinkInfo & { shift: Pick<ShiftSignupConfirmation, "starts_at" | "ends_at" | "time_zone" | "place"> };

const fromShiftConfirmation = (c?: ShiftSignupConfirmation): ShiftLinkInfo | undefined =>
  c && {
    organisation: c.organisation_name,
    title: c.title,
    shift: { starts_at: c.starts_at, ends_at: c.ends_at, time_zone: c.time_zone, place: c.place },
    done: c.confirmed,
  };

// A petition's link also says whether the person had signed before, when
// this signature was not counted again.
type PetitionLinkInfo = LinkInfo & { alreadySigned: boolean };

const fromPetitionConfirmation = (c?: PetitionConfirmation): PetitionLinkInfo | undefined =>
  c && { organisation: c.organisation_name, title: c.title, done: c.confirmed, alreadySigned: c.already_signed };

// An event's link also says when and where it is, and how the answer
// stands: going, on the waitlist, or (for someone who had answered before)
// what they answered then.
type EventLinkInfo = LinkInfo & { event: Pick<EventConfirmation, "starts_at" | "ends_at" | "time_zone" | "place" | "status"> };

const fromEventConfirmation = (c?: EventConfirmation): EventLinkInfo | undefined =>
  c && {
    organisation: c.organisation_name,
    title: c.title,
    event: { starts_at: c.starts_at, ends_at: c.ends_at, time_zone: c.time_zone, place: c.place, status: c.status },
    done: c.status !== "pending",
  };

const fromUnsubscription = (u?: Unsubscription): LinkInfo | undefined =>
  u && { organisation: u.from_name, done: u.unsubscribed };

async function readConfirmation(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.GET("/v1/signup/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromConfirmation(data) };
}

async function confirm(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.POST("/v1/signup/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromConfirmation(data) };
}

async function readShiftConfirmation(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.GET("/v1/volunteer-shift/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromShiftConfirmation(data) };
}

async function confirmShift(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.POST("/v1/volunteer-shift/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromShiftConfirmation(data) };
}

async function readPetitionConfirmation(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.GET("/v1/petition/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromPetitionConfirmation(data) };
}

async function confirmPetition(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.POST("/v1/petition/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromPetitionConfirmation(data) };
}

async function readEventConfirmation(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.GET("/v1/event/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromEventConfirmation(data) };
}

async function confirmEvent(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.POST("/v1/event/confirm", { params: { query: { token } } });
  return { status: response.status, info: fromEventConfirmation(data) };
}

async function readUnsubscribe(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.GET("/v1/unsubscribe", { params: { query: { token } } });
  return { status: response.status, info: fromUnsubscription(data) };
}

async function unsubscribe(token: string) {
  const api = publicApi();
  if (!api) return noApi;
  const { data, response } = await api.POST("/v1/unsubscribe", { params: { query: { token } } });
  return { status: response.status, info: fromUnsubscription(data) };
}

// The page behind the link in a signup form's confirmation email.
export function ConfirmSignup({ token }: { token: string }) {
  return <LinkAction namespace="SignupConfirm" token={token} read={readConfirmation} act={confirm} />;
}

// The page behind the link in a volunteer shift's email (decision 0063):
// following it makes the held place the person's.
export function ConfirmShift({ token }: { token: string }) {
  return <LinkAction namespace="ShiftConfirm" token={token} read={readShiftConfirmation} act={confirmShift} details={(info) => <ShiftDetails shift={info.shift} />} />;
}

function ShiftDetails({ shift }: { shift: ShiftLinkInfo["shift"] }) {
  const t = useTranslations("ShiftConfirm");
  const format = useFormatter();
  return (
    <dl className="mt-4 grid gap-1 text-[15px] leading-[22px]">
      <dt className="sr-only">{t("when")}</dt>
      <dd>{shiftTimes(format, shift, shift.time_zone)}</dd>
      {shift.place && (
        <>
          <dt className="sr-only">{t("where")}</dt>
          <dd>{shift.place}</dd>
        </>
      )}
    </dl>
  );
}

// The page behind the link in a petition's email (decision 0068):
// following it counts the signature.
export function ConfirmPetition({ token }: { token: string }) {
  return <LinkAction namespace="PetitionConfirm" token={token} read={readPetitionConfirmation} act={confirmPetition} details={(info) => <AlreadySigned info={info} />} />;
}

function AlreadySigned({ info }: { info: PetitionLinkInfo }) {
  const t = useTranslations("PetitionConfirm");
  if (!info.done || !info.alreadySigned) return null;
  return <p className="mt-3 text-[15px] leading-[22px] text-muted">{t("alreadySigned")}</p>;
}

// The page behind the link in an event's email (decision 0071):
// following it counts the answer.
export function ConfirmEvent({ token }: { token: string }) {
  return <LinkAction namespace="EventConfirm" token={token} read={readEventConfirmation} act={confirmEvent} details={(info) => <EventDetails info={info} />} />;
}

function EventDetails({ info }: { info: EventLinkInfo }) {
  const t = useTranslations("EventConfirm");
  const format = useFormatter();
  const { event } = info;
  const standing = event.status === "going" || event.status === "attended" ? "going" : event.status === "waitlisted" ? "waitlisted" : event.status === "pending" ? null : "other";
  return (
    <>
      <dl className="mt-4 grid gap-1 text-[15px] leading-[22px]">
        <dt className="sr-only">{t("when")}</dt>
        <dd>{eventTimes(format, event, event.time_zone)}</dd>
        {event.place && (
          <>
            <dt className="sr-only">{t("where")}</dt>
            <dd>{event.place}</dd>
          </>
        )}
      </dl>
      {standing && <p className="mt-3 text-[15px] leading-[22px] text-muted">{t(`standing.${standing}`)}</p>}
    </>
  );
}

// The page behind the unsubscribe link in a mailing's footer. A test
// message's link carries the token "test" and does nothing (decision 0022).
export function Unsubscribe({ token }: { token: string }) {
  const t = useTranslations("Unsubscribe");
  if (token === "test") {
    return (
      <PublicPage>
        <Notice title={t("test.title")} body={t("test.body")} />
      </PublicPage>
    );
  }
  return <LinkAction namespace="Unsubscribe" token={token} read={readUnsubscribe} act={unsubscribe} />;
}
