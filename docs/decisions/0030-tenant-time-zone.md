# 0030: A time zone per tenant

Date: 2026-12-03

Tenants had no time zone (decision 0027, gaps). The API decided "overdue"
with the database's date, which is UTC in production, so a case due today
turned late at 7 or 8 p.m. Eastern; the web app showed and scheduled every
time in Eastern time, wherever the office was.

## Decisions

- **`tenants.time_zone`**, one of Canada's eight zones as IANA names
  (Newfoundland, Atlantic, Eastern, Central, Saskatchewan, Mountain,
  Pacific, Yukon), checked by the database and the API. Every tenant
  starts on `America/Toronto`; owners and admins change it with `PATCH
  /v1/tenants/{tenant_id}` (`tenant.update`), from Settings. A list, not
  any IANA name: offices are Canadian, and a short list is easy to choose
  from and to check.
- **"Today" is the date on the tenant's clock** (`tenants.Tenant.Today`).
  The cases queries take it as a parameter instead of `current_date`, and
  so do "needs attention", Today's tasks and the check that consent to
  act is not in the future. "Quiet for 14 days" stays a duration, not
  dates.
- **The API carries Go's time zone database** (`time/tzdata` in
  cmd/server), since the image has none.
- **The web app works on the workspace's clock.** The app layout gives it
  to every client component (next-intl's `timeZone`); the few server
  pages that format times pass it themselves. Posts are written and shown
  in it; due dates, "late" and the latest day for consent use its today.
  Public pages and the landing page keep Eastern time.

## Not yet

- Choosing the zone when a tenant is created (it can be changed right
  after, in Settings).
- Emails and exported files do not use it yet.

Both are in docs/before-launch.md.

## Update 2026-12-03

- **Three more zones, for the places that keep standard time all year:**
  `America/Atikokan` (Eastern standard: Atikokan, Southampton Island),
  `America/Blanc-Sablon` (Atlantic standard: Quebec's Lower North Shore)
  and `America/Creston` (Mountain standard). One Mountain-standard choice
  covers Creston and the Peace River towns: tzdata's
  `America/Dawson_Creek` and `America/Fort_Nelson` have the same rules
  today, and three identical options would only confuse; the label names
  all four towns. Migration 00032 widens the database's check. Its Down
  moves a tenant on one of the three to the zone with the same standard
  time (Toronto, Halifax, Edmonton), so it never fails; they then have
  daylight time again until someone chooses.
- **The zone database is in the tenants package** (`time/tzdata`), not
  only in cmd/server, so the worker and tests have it too. The zones are
  loaded once at start, and a zone that does not load stops the program;
  a stored zone not in the list (which the database refuses) is logged,
  with the tenant's id only, and Eastern is used.
- **One list, checked in four places.** Tests fail if tenants.TimeZones,
  the database's check, the contract's enum and the web app's list differ.
- **An older API without `time_zone`** puts the web app on Eastern, not
  on UTC.
