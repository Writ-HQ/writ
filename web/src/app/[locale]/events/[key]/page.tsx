import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";

import { EventRsvp } from "@/components/public/event-rsvp";

type Props = { params: Promise<{ locale: string; key: string }> };

// An event's public page (decision 0071). Shared by link, never listed:
// search engines are asked to leave it out.
export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("EventRsvp");
  return { title: t("metaTitle"), robots: { index: false, follow: false } };
}

export default async function EventRsvpPage({ params }: Props) {
  const { key } = await params;
  return <EventRsvp eventKey={key} />;
}
