// Wording the audit log (decision 0043). The API names each event's action
// as "entity.verb"; the web app words the ones it knows and shows the rest
// as they are. A test keeps this list in step with the actions the API
// records.

export const knownActions = [
  "activity.deleted",
  "api_key.created",
  "api_key.revoked",
  "assistant.asked",
  "assistant.turned_off",
  "assistant.turned_on",
  "automatic_message.sent",
  "automatic_message.updated",
  "billing.cancelled",
  "billing.card_changed",
  "billing.checkout_started",
  "billing.customer_created",
  "billing.plan_changed",
  "billing.status_changed",
  "billing.subscribed",
  "breach.assessed",
  "breach.closed",
  "breach.commissioner_reported",
  "breach.people_notified",
  "breach.reopened",
  "breach.reported",
  "case.deleted",
  "case.restored",
  "case_document.deleted",
  "case_document.downloaded",
  "case_document.infected",
  "case_document.uploaded",
  "case_email.deleted",
  "case_email.filed",
  "case_email.received",
  "case_email.refused",
  "case_mailbox.rotated",
  "event.cancelled",
  "event.created",
  "event.deleted",
  "event.updated",
  "event_rsvp.confirmed",
  "event_rsvp.created",
  "event_rsvp.promoted",
  "event_rsvp.status_changed",
  "export.downloaded",
  "export.requested",
  "field.created",
  "field.deleted",
  "field.updated",
  "import.committed",
  "import.undone",
  "invitation.email_rejected",
  "invitation.emailed",
  "invitation.revoked",
  "list.assignees_changed",
  "list.deleted",
  "mail_settings.updated",
  "mailbox.connected",
  "mailbox.disconnected",
  "mailbox.needs_reconnect",
  "email.sent",
  "sending_domain.added",
  "sending_domain.changed",
  "sending_domain.verified",
  "sending_domain.failed",
  "sending_domain.broken",
  "sending_domain.removed",
  "mailing.cancelled",
  "mailing.review_approved",
  "mailing.review_refused",
  "mailing.review_requested",
  "mailing.review_withdrawn",
  "mailing.schedule_failed",
  "mailing.scheduled",
  "mailing.sent",
  "mailing.test_groups_failed",
  "mailing.unscheduled",
  "mailing.winner_chosen",
  "member.invited",
  "member.joined",
  "member.removed",
  "member.role_changed",
  "membership.created",
  "membership_type.created",
  "membership_type.updated",
  "organisation.deleted",
  "payment.received",
  "payment.refunded",
  "payment.requested",
  "payment_account.connected",
  "payment_account.disconnected",
  "payment_subscription.cancelled",
  "payment_subscription.failed",
  "payment_subscription.started",
  "payment_subscription.stopped",
  "person.access_report",
  "person.deleted",
  "person.erased",
  "person.merged",
  "person.restored",
  "person_membership.cancelled",
  "person_membership.deleted",
  "person_membership.renewed",
  "person_membership.started",
  "petition.closed",
  "petition.created",
  "petition.deleted",
  "petition.opened",
  "petition.sheet_opened",
  "petition.updated",
  "petition_signature.confirmed",
  "petition_signature.removed",
  "retention.purged",
  "riding.chosen",
  "riding.cleared",
  "shift.created",
  "shift.deleted",
  "shift.updated",
  "shift_signup.confirmed",
  "shift_signup.created",
  "shift_signup.status_changed",
  "signup.confirmed",
  "signup_form.created",
  "signup_form.deleted",
  "signup_form.updated",
  "social_account.auto_replies_changed",
  "social_account.connected",
  "social_account.disconnected",
  "social_account.history_imported",
  "social_account.needs_reconnect",
  "social_comment.deleted",
  "social_comment.hidden",
  "social_comment.replied",
  "social_comment.unhidden",
  "social_media.uploaded",
  "social_post.approved",
  "social_post.created",
  "social_post.deleted",
  "social_post.failed",
  "social_post.published",
  "social_post.rejected",
  "social_post.submitted",
  "social_post.updated",
  "social_thread.auto_replied",
  "social_thread.deleted",
  "social_thread.linked",
  "social_thread.replied",
  "social_thread.unlinked",
  "suggestion.approved",
  "suggestion.dismissed",
  "tag.deleted",
  "tag.renamed",
  "task.deleted",
  "tenant.billing_changed",
  "tenant.created",
  "tenant.setup_applied",
  "tenant.suspended",
  "tenant.unsuspended",
  "tenant.updated",
  "topic.deleted",
  "topic.renamed",
  "volunteer_hours.deleted",
  "volunteer_hours.recorded",
  "volunteer_hours.updated",
  "volunteer_profile.updated",
  "volunteer_skill.created",
  "volunteer_skill.updated",
  "webhook.created",
  "webhook.deleted",
  "webhook.secret_rotated",
  "webhook.updated",
] as const;

export type KnownAction = (typeof knownActions)[number];

/** The kinds of thing the log can be filtered by, most asked for first. */
export const areas = ["person", "case", "export", "import", "mailing", "membership", "social_post", "social_thread", "social_account", "tenant"] as const;
export type Area = (typeof areas)[number];

export function isArea(value: string | undefined): value is Area {
  return (areas as readonly string[]).includes(value ?? "");
}

/**
 * The message key for an action, or null for one this app does not know
 * (the page then shows the action itself). Keys cannot hold dots.
 */
export function actionKey(action: string): string | null {
  return (knownActions as readonly string[]).includes(action) ? action.replace(".", "__") : null;
}

/** Where in the app the thing an event happened to can be opened, if anywhere. */
export function entityHref(entityType: string, id: string | null): string | null {
  if (!id) return null;
  switch (entityType) {
    case "person":
      return `/app/contacts/${id}`;
    case "case":
      return `/app/casework/${id}`;
    case "social_thread":
      return `/app/inbox/${id}`;
    case "breach":
      return `/app/settings/breaches/${id}`;
    default:
      return null;
  }
}
