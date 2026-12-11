# Giving a demo on a laptop

Writ's app runs only locally for now: the API, its database and Zitadel
are not deployed anywhere (staging has never been applied). A Vercel link
shows the public site and `/en/preview` (the overview with made-up data),
but signing in there does not work. To show the whole app, run it on a
laptop and share the screen.

## Once, on the laptop

1. Set up the local stack as in [zitadel-local.md](zitadel-local.md):
   `make db-up`, `make zitadel-up`, `make zitadel-seed` (put the lines it
   prints in `.env` and `web/.env.local`), `make migrate`.
2. Start the API (`make run`), the worker (`make worker`, with `MAIL_FROM`
   and `MAIL_DIR` set, so the sent mailing is written to files) and the web
   app (`npm --prefix web run dev`). Set `TENANT_SELF_SERVE=true` in `.env`
   and keep `SIGNIN_REQUIRE_MFA=false` in `web/.env.local`.
3. Run `make demo-seed`
   ([demo.py](../../infra/zitadel/local/demo.py)). It prints the login.

## The demo

Log in at http://localhost:3000/en/login as `demo@example.ca`, password
`Writ-Demo-2026!` (the owner, Avery Demo). The teammates have the same
password: `sam.okafor@example.ca` (admin), `lea.tremblay@example.ca`
(staff) and `noah.singh@example.ca` (volunteer), to show what each role
sees.

There are two workspaces, switched from the menu at the top right:

* **Lakeview Constituency Office** (an office): casework, contacts,
  lists, the social inbox, scheduled posts, email and a signup form.
* **Green Streets Alliance** (an advocacy group): petitions, memberships
  and volunteer shifts as well.

Everything is made up: names, addresses (example.ca), and 555-01xx phone
numbers. Facebook and Instagram are the stand-in (pages named "Stand-in
Page"), email goes to `MAIL_DIR` rather than anyone's inbox, and Payments
needs a Stripe account, so leave it out.

## Again

Running `make demo-seed` again keeps workspaces the demo owner already has.
To start over, reset the local database (`make db-down`, remove its
volume, `make db-up`, `make migrate`) and run it again. A person may make
three workspaces a day, so do not reset more than once a day.
