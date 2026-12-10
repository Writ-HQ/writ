# 0062: Memberships

Date: 2026-12-10

Part one of issue #129, the nonprofit pack. This part is the API, the
database and the jobs. The web screens come next, then volunteer shifts
(decision 0063).

## What changed

- **Membership types** (module `memberships`, table `membership_types`).
  - Each type has a name in English, French or both (at most 100
    characters).
  - A term lasts 1, 3, 6, 12 or 24 months, or for life (`term_months`
    null).
  - A price per term is optional, from $1 to $100,000. A type with no
    price is free.
  - A workspace has at most 50 types. A type is archived, never deleted:
    an archived type takes no new members, and its members stay.
  - Each type counts its members that hold today (`members`).
  - A type's term cannot change once anyone has a membership of it,
    deleted ones included (409): that would change what earlier terms
    meant. Make a new type instead.
- **Memberships** (table `person_memberships`; `memberships` was
  already the team's table).
  - A person has at most one live membership of each type.
  - A membership has a first day (`joined_on`), a last day (`ends_on`,
    null for life) and its terms, latest first.
  - Each term (table `membership_terms`) says how it was paid:
    `payment` (a payment link), `cash`, `cheque`, `etransfer`, `other`
    or `free`. It may have an amount and a note (at most 500
    characters). Notes may name people: they are never logged.
  - Status is worked out on the workspace's clock, never stored:
    - `pending`: no term yet, waiting for a payment;
    - `active`;
    - `ending`: its last day is 30 days away or less, the day the first
      reminder goes; never for a one-month type, which the next monthly
      payment renews;
    - `lapsed`: its last day has passed;
    - `cancelled`.
- **Terms.**
  - A term ends the day before the same day of the month comes round:
    12 months from 15 June 2030 ends on 14 June 2031. When the month is
    shorter, the next term starts on its last day, so one month from 31
    January ends on 27 February (28 in a leap year).
  - A renewal starts the day after the current term ends. A membership
    that has lapsed, or is pending, starts again today.
  - A renewal by hand takes back a cancellation, and so does a payment
    asked once or the first of a monthly one. A later monthly payment
    adds its month but leaves the membership cancelled: cancelling in
    Writ does not stop Stripe, so `monthly_payments` on a membership
    says whether Stripe still takes them, and the team cancels there
    too.
  - A membership for life takes one term and no more (409).
- **Paid by hand or by a link.**
  - Staff record a first term or a renewal by hand. `paid_by: later`
    makes a pending membership with no term.
  - `POST /memberships/{id}/payment-link` asks the payments module
    (decision 0057) for a link for the type's price, for the member:
    monthly for a one-month type, once otherwise. It needs both
    `membership.write` and `payment.request`. A free type, or a
    membership for life that has its term, cannot have a link (409).
  - The payment carries its purpose (`payments.purpose_kind` and
    `purpose_id`; `membership_id` on every payment in the API).
  - When it is paid, the worker's payments job calls the memberships
    module's hook in the same transaction. The hook adds a term: one
    month for each monthly payment, the type's term otherwise. A
    payment adds at most one term (unique `payment_id`), so an event
    worked twice changes nothing.
  - If the membership was deleted after its link was made, the term goes
    to the person's live membership of the same type, or a new one: a
    payment is never lost.
  - **The payments module is Aryadeep's.** The purpose columns, the
    `PaidHook` on `EventWorker`, and the exported `ToAPI` and `Problem`
    need his review.
- **Who may do what.**
  - `membership.read` and `membership.write` (owners, admins and
    staff): see memberships, add them, renew and cancel them.
  - `membership.manage` (owners and admins): manage types, and delete a
    membership recorded by mistake.
  - Volunteers see none.
  - Every operation is in the nonprofit pack (`x-writ-pack: nonprofit`):
    404 for offices, campaigns and businesses.
  - API keys may list types, and list and read memberships. They do not
    record terms: a sync that could write would make money records no
    one in the team entered.
- **Reminders to members.** A new automatic message switch,
  `membership_ending` (decision 0051), only for workspaces with the
  nonprofit pack.
  - It emails a member 30 days before their membership's last day and
    on the day, between 9 a.m. and 8 p.m. on the workspace's clock.
  - Only to people opted in to email, with an unsubscribe link, as the
    other switches.
  - At most once for each membership, last day and reminder. A renewal
    moves the last day, so the next term gets its own reminders.
  - In its text, `{membership}` becomes the type's name (the other
    language's if it has none in this one) and `{end_date}` the last day,
    written out in the message's language.
  - Cancelled and deleted memberships get none, nor do one-month
    memberships, which the next payment renews.
- **Reminders to the team.** Today has two new kinds, after the case
  lines: `memberships_lapsed` (last day in the past 30 days) and
  `memberships_ending` (as the status), for roles with
  `membership.read` in workspaces with the pack. Cancelled and
  one-month memberships are not counted. When the case and task lines
  fill the five places, the first membership line takes the last one,
  so the team always sees them.
- **Webhooks.** `membership.started`, `membership.renewed` and
  `membership.cancelled`, with `membership_id`, `type_id` and
  `person_id`. With personal data, they carry the person, as person
  events do. A membership lapsing is not an event: nothing happens at
  that moment.
- **Audit.** `membership_type.created` and `.updated`;
  `person_membership.started`, `.renewed`, `.cancelled` and `.deleted`
  (`membership.*` is already the team's).
- **Merging and erasing.**
  - Merging two people moves the duplicate's memberships. Where both
    have the same type, the kept membership takes the other's terms: it
    starts on the earlier first day and ends on the later last day
    (never, if either is for life). It is cancelled only if both were.
    The other is deleted; its cancellations move with its terms, and
    payment links asked for it now pay for the kept one.
  - `purge erase` deletes the person's memberships, terms and
    cancellations.
  - `purge retention` deletes those of the people it purges, and
    memberships deleted more than 90 days ago, with their terms and
    cancellations.

- **Timeline and exports** (added with the web screens).
  - A person's timeline (decision 0054) has a `memberships` source, for
    roles with `membership.read` in workspaces with the pack: each term
    recorded (`membership_started` for the first recorded,
    `membership_renewed` after, so a term a merge brings in renews even
    when it began earlier) and each cancellation
    (`membership_cancelled`), with the type's names, the term's days and
    how it was paid.
  - Cancellations are kept in their own table,
    `membership_cancellations` (append-only, like terms), because a
    renewal clears `person_memberships.cancelled_at`: the timeline shows
    every cancellation, even one taken back. Migration 00068 copies the
    memberships cancelled before it.
  - An export (decision 0020) from a workspace with the pack has a
    Memberships column after Organisations: each live membership as
    "Annual (Active, last day 2031-06-14)", status on the workspace's
    clock (`tenants.TodayOf`), in the export's language.
  - A person's access report (decision 0042) has a Memberships part:
    each membership, where it stands, and its terms with how they were
    paid and their notes.
- **Web screens.** Memberships is a sidebar section in the pack
  (`/app/memberships`): the list filtered by status and type in the URL,
  adding a membership (person found by search, or from their page),
  one membership's page with its terms and the renew, payment link,
  cancel and delete actions, and kinds of membership for owners and
  admins (`/app/memberships/types`). The person page has a Memberships
  card, Today words the two new kinds and links them to the list, and a
  cancelled membership that Stripe still takes monthly payments for says
  to cancel them in Stripe too.

## Not now

- Family or household memberships.
- Filtering lists by membership.

## Why

- Status is computed rather than stored so that nothing has to run at
  midnight to make a membership lapse, and every screen agrees.
- Terms are kept separately so that the history of payments stays when a
  membership is renewed, cancelled or merged.
- The payment hook runs inside the payment's own transaction, so a paid
  link and its term are recorded together or not at all.
