# 0084: Turning staging off and on with one command

Date: 2026-12-14

## Why

Staging is always on (decision 0082), which suits the team while it
works on it, but there are no real users yet and the team does not want
to pay for days nobody uses it. A fixed schedule (working hours) was
tried and got in the way; turning it off and on by hand, when wanted,
is what is asked for.

## Decision

- **`make staging-off`** (infra/scripts/staging-power.sh): holds the
  alarm emails, disables the nightly purge's schedule, sets the API,
  worker, web and Zitadel services to no tasks (remembering each count
  in the tag `writ:desired-when-on`), and stops both databases.
- **`make staging-on`**: starts the databases and waits for them, then
  Zitadel, then the API, worker and web app at their remembered counts,
  then turns the purge and alarm emails back on.
- **`make staging-status`** says what runs.
- A test runs the script against a stand-in `aws` (in `make
  infra-check`, so CI runs it).

## Consequences

- Off, staging still costs a little: the load balancer, firewall, NAT
  instance, storage, secrets and DNS.
- AWS restarts a stopped database after seven days; `off` again stops
  it.
- A Terraform apply puts the services' task counts and the purge
  schedule back to Terraform's values, so after an apply staging is on.
  Deploys while off fail at the migration and change nothing.
