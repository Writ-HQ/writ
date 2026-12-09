"use client";

import { useTranslations } from "next-intl";

import type { ActionResult } from "@/lib/actions/result";
import { MAX_TAG, MAX_TOPIC } from "@/lib/people/fields";

import { NameList } from "./name-list";
import { SettingsCard } from "./settings-card";

type Named = { id: string; name: string };

/** The workspace's tags: renamed or deleted here, for everyone who has them. New ones are made in Contacts. */
export function TagSettings({
  headingId,
  tags,
  rename,
  remove,
}: {
  headingId: string;
  tags: Named[];
  rename: (locale: string, id: string, name: string) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.settings.tags");
  const c = useTranslations("App.settings");
  return (
    <SettingsCard headingId={headingId} title={t("title")} body={t("body")}>
      <NameList
        items={tags}
        max={MAX_TAG}
        rename={rename}
        remove={remove}
        words={{
          empty: t("empty"),
          rename: c("rename"),
          renameLabel: (name) => c("renameLabel", { name }),
          save: c("save"),
          cancel: c("cancel"),
          remove: c("delete"),
          removeTitle: (name) => t("deleteTitle", { name }),
          removeBody: t("deleteBody"),
          renamed: t("renamed"),
          removed: t("deleted"),
          conflict: t("conflict"),
        }}
      />
    </SettingsCard>
  );
}

/** The workspace's case topics: added, renamed and deleted here. */
export function TopicSettings({
  headingId,
  topics,
  create,
  rename,
  remove,
}: {
  headingId: string;
  topics: Named[];
  create: (locale: string, name: string) => Promise<ActionResult>;
  rename: (locale: string, id: string, name: string) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.settings.topics");
  const c = useTranslations("App.settings");
  return (
    <SettingsCard headingId={headingId} title={t("title")} body={t("body")}>
      <NameList
        items={topics}
        max={MAX_TOPIC}
        create={create}
        rename={rename}
        remove={remove}
        words={{
          empty: t("empty"),
          rename: c("rename"),
          renameLabel: (name) => c("renameLabel", { name }),
          save: c("save"),
          cancel: c("cancel"),
          remove: c("delete"),
          removeTitle: (name) => t("deleteTitle", { name }),
          removeBody: t("deleteBody"),
          renamed: t("renamed"),
          removed: t("deleted"),
          conflict: t("conflict"),
          add: t("add"),
          addLabel: t("addLabel"),
          added: t("added"),
        }}
      />
    </SettingsCard>
  );
}
