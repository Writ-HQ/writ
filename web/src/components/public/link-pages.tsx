"use client";

import { useTranslations } from "next-intl";

import type { components } from "@/lib/api/schema.gen";
import { publicApi } from "@/lib/public-api";

import { type LinkInfo, LinkAction } from "./link-action";
import { Notice, PublicPage } from "./public-page";

type SignupConfirmation = components["schemas"]["SignupConfirmation"];
type Unsubscription = components["schemas"]["Unsubscription"];

const noApi = { status: 0 };

const fromConfirmation = (c?: SignupConfirmation): LinkInfo | undefined =>
  c && { organisation: c.organisation_name, title: c.title, thanks: c.thanks, done: c.confirmed };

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
