// Booking a demo: the Cal.com event the /demo page shows. Cal.com is a
// third party, so its calendar loads only when the visitor asks for it
// (components/demo/cal-booking.tsx); until then the page sends nothing to
// Cal.com and Cal.com sets no cookie.

/** Cal.com's own site, where the embed script and calendar come from. */
export const CAL_ORIGIN = "https://app.cal.com";

/** The embed script, as Cal.com's inline embed code loads it. */
export const CAL_EMBED_SCRIPT = `${CAL_ORIGIN}/embed/embed.js`;

/** The event to book: the Writ team's 30-minute demo. */
export const CAL_LINK = "ashish-xcdnnk/30min";

/** The embed's namespace, so it does not clash with another Cal embed. */
export const CAL_NAMESPACE = "writ-demo";

/** The id of the element the calendar is drawn into. */
export const CAL_ELEMENT_ID = "writ-demo-calendar";

/**
 * Settings for the calendar: a month view (time slots on small screens),
 * the light theme, and Writ's black ink as the accent colour. The event's details
 * stay shown so the visitor sees how long the call is.
 */
export function calendarSettings() {
  return {
    inline: {
      elementOrSelector: `#${CAL_ELEMENT_ID}`,
      calLink: CAL_LINK,
      config: { layout: "month_view", useSlotsViewOnSmallScreen: "true", theme: "light" },
    },
    ui: {
      theme: "light",
      hideEventTypeDetails: false,
      layout: "month_view",
      cssVarsPerTheme: { light: { "cal-brand": "#000000" }, dark: { "cal-brand": "#ffffff" } },
    },
  } as const;
}
