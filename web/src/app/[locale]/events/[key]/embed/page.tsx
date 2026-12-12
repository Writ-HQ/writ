import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { EventRsvp } from "@/components/public/event-rsvp";

type Props = { params: Promise<{ locale: string; key: string }> };

// An event's page made to sit inside a team's own website, in a frame
// (decision 0071). With signup forms' and petitions' embed pages, the only
// paths other sites may frame (next.config.ts). Left out of search like
// the page.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("EventRsvp");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function EmbeddedEventPage({ params }: Props) {
  const { key } = await params;
  return <EventRsvp eventKey={key} embed />;
}
