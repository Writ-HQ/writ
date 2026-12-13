import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";
import { Suspense } from "react";

import { buttonStyles } from "@/components/app/button";
import { FilterChip } from "@/components/app/filter-chip";
import { CasesView } from "@/components/cases/cases-view";
import { PeopleView } from "@/components/contacts/people-view";
import { account } from "@/components/dashboard/data";
import { Card, PageTitle } from "@/components/dashboard/kit";
import {
  caseworkData,
  contactsData,
  emailData,
  eventsData,
  inboxAccounts,
  inboxData,
  ME,
  SCREENS,
  tasksData,
  teammates,
  type Screen,
} from "@/components/dashboard/screens-data";
import { DashboardShell } from "@/components/dashboard/shell";
import { MailingsView } from "@/components/email/mailings-view";
import { EventsTable } from "@/components/events/events-table";
import { InboxView } from "@/components/inbox/inbox-view";
import { TaskList } from "@/components/tasks/task-list";
import { routing } from "@/i18n/routing";
import { toThreadRow } from "@/lib/inbox/inbox";
import { whens } from "@/lib/events/events";
import { dues, views } from "@/lib/tasks/tasks";
import { todayIn } from "@/lib/workspace/time-zone";

import { previewAddTask, previewChangeTask, previewDeleteTask, previewSearchPeople } from "../actions";

type Props = { params: Promise<{ locale: string; screen: string }> };

const ZONE = "America/Toronto";
const HOUR_MS = 3_600_000;

/** The start of the current hour: the fictional dates are counted from it. */
const thisHour = () => Math.floor(Date.now() / HOUR_MS) * HOUR_MS;
const isScreen = (s: string): s is Screen => (SCREENS as readonly string[]).includes(s);

/** The sidebar section each screen belongs to. */
const SECTION = { contacts: "contacts", casework: "casework", email: "email", inbox: "inbox", events: "events", tasks: "tasks" } as const;

export function generateStaticParams() {
  return SCREENS.map((screen) => ({ screen }));
}

export const dynamicParams = false;

/** Rebuilt hourly, so dates counted from today stay current. */
export const revalidate = 3600;

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { screen } = await params;
  const t = await getTranslations("Dashboard.nav");
  return { title: `${isScreen(screen) ? t(SECTION[screen]) : ""} — Writ`, robots: { index: false } };
}

// One of the app's screens with fictional data only, for the features page,
// which frames it. Each is the app's own view fed with made-up data in the
// API's shape (screens-data.ts), so it shows what Writ really does. Public,
// like /preview: it calls no API and reads no session, its actions refuse
// (../actions.ts), and only this site may frame it (next.config.ts).
export default async function PreviewScreen({ params }: Props) {
  const { locale, screen } = await params;
  if (!hasLocale(routing.locales, locale) || !isScreen(screen)) notFound();
  const tn = await getTranslations("Dashboard");
  const now = thisHour();
  const today = todayIn(ZONE, new Date(now));
  const title = <PageTitle title={tn(`nav.${SECTION[screen]}`)} description={tn(`about.${SECTION[screen]}`)} action={await action(screen)} />;
  return (
    <DashboardShell account={account} current={SECTION[screen]}>
      {title}
      <Suspense>{await body(screen, locale, today, now)}</Suspense>
    </DashboardShell>
  );
}

/** The button a screen shows beside its title, as the app does. */
async function action(screen: Screen) {
  const label = {
    casework: ["App.casework", "email"],
    email: ["App.email", "new"],
    events: ["App.events", "add"],
  } as const;
  if (!(screen in label)) return undefined;
  const [ns, key] = label[screen as keyof typeof label];
  const t = await getTranslations(ns);
  return <span className={buttonStyles({ variant: screen === "casework" ? "secondary" : "primary" })}>{t(key)}</span>;
}

async function body(screen: Screen, locale: "en" | "fr", today: string, now: number) {
  switch (screen) {
    case "contacts": {
      const { rows, tags, lists } = contactsData(locale);
      return (
        <PeopleView
          rows={rows}
          nextCursor={null}
          tags={tags}
          lists={lists}
          listId={null}
          filters={{ tagId: null, language: null }}
          canOpen
          canSearch
          canAdd
          canImport
          canExport
          manageLists
          everyone
          search={previewSearchPeople}
        />
      );
    }
    case "casework": {
      const { cases, topics } = caseworkData(locale, today, now);
      return (
        <CasesView
          cases={cases}
          nextCursor={null}
          filters={{ status: "active", topicId: null, assignee: null, attention: false, cursor: null }}
          topics={topics}
          team={teammates}
          canOpen
          canManageTopics
        />
      );
    }
    case "email": {
      const { mailings, lists } = emailData(locale, now);
      return (
        <div className="mt-6">
          <MailingsView mailings={mailings} nextCursor={null} lists={lists} />
        </div>
      );
    }
    case "inbox":
      return <InboxView rows={inboxData(locale, now).map((th) => toThreadRow(th))} nextCursor={null} filters={{ kind: "all", status: "open", unread: false, accountId: null, cursor: null }} accounts={[...inboxAccounts]} now={new Date(now).toISOString()} />;
    case "events": {
      const t = await getTranslations("App.events");
      return (
        <>
          <nav aria-label={t("whenLabel")} className="mt-6 flex flex-wrap gap-1.5">
            {whens.map((w) => (
              <FilterChip key={w} on={w === "upcoming"} href="/preview/events">
                {t(`when.${w}`)}
              </FilterChip>
            ))}
          </nav>
          <Card className="mt-4">
            <EventsTable events={eventsData(locale, now)} timeZone={ZONE} />
          </Card>
        </>
      );
    }
    case "tasks": {
      const t = await getTranslations("App.tasks");
      return (
        <>
          <div className="mt-6 flex flex-wrap items-center gap-x-4 gap-y-2">
            <nav aria-label={t("viewLabel")} className="flex flex-wrap gap-1.5">
              {views.map((v) => (
                <FilterChip key={v} on={v === "mine"} href="/preview/tasks">
                  {t(`views.${v}`)}
                </FilterChip>
              ))}
            </nav>
            <nav aria-label={t("dueLabel")} className="flex flex-wrap gap-1.5">
              <FilterChip on href="/preview/tasks">
                {t("dues.any")}
              </FilterChip>
              {dues.map((d) => (
                <FilterChip key={d} on={false} href="/preview/tasks">
                  {t(`dues.${d}`)}
                </FilterChip>
              ))}
            </nav>
          </div>
          <Card className="mt-4">
            <TaskList
              tasks={tasksData(locale, today, now)}
              team={teammates}
              me={ME}
              today={today}
              canWrite
              empty={t("none")}
              actions={{ add: previewAddTask, change: previewChangeTask, remove: previewDeleteTask }}
            />
          </Card>
        </>
      );
    }
  }
}
