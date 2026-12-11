#!/usr/bin/env python3
"""Fills the local Writ with a demo: a login, a team and two workspaces of
made-up data, to show the whole app on a laptop (docs/runbooks/demo.md).

With the local stack running (`make db-up`, `make zitadel-up`,
`make zitadel-seed`, `make migrate`, `make run`, `make worker` and the web
app), run it from the repository root:

    python3 infra/zitadel/local/demo.py

It makes, in the local Zitadel, the demo owner and three teammates (password
only: the local instance does not force a second step), then signs each in
the way the web app does and calls the API as them:

  * "Lakeview Constituency Office" (an office): people, households, tags,
    custom fields, consent, organisations, cases with notes, tasks,
    activities, saved lists, mail settings, a template, a sent mailing, a
    draft and a scheduled one, a signup form, a stand-in Facebook Page and
    Instagram account with conversations, and posts waiting for approval
    and scheduled;
  * "Green Streets Alliance" (an advocacy group): people, a petition,
    membership types and members, volunteer skills, shifts with places,
    and hours.

A workspace the demo owner already has is left as it is, so running it
again changes nothing; to start over, reset the local database. Every name,
address, email address and phone number is fictional (555-01xx numbers,
example.ca addresses). Local only: it refuses any Zitadel or API but
localhost. Needs only Python 3.
"""
import json
import os
import sys
import urllib.error
import urllib.request
from datetime import date, datetime, time, timedelta, timezone
from zoneinfo import ZoneInfo

from zitadel_local import Authorization, Client, token, web_client_id

API = os.environ.get("PUBLIC_API_URL", "http://localhost:8080")
if not API.startswith("http://localhost"):
    sys.exit("The demo runs against the local API only.")

PASSWORD = "Writ-Demo-2026!"
OWNER = ("demo@example.ca", "Avery", "Demo")
TEAM = [
    ("sam.okafor@example.ca", "Sam", "Okafor", "admin"),
    ("lea.tremblay@example.ca", "Léa", "Tremblay", "staff"),
    ("noah.singh@example.ca", "Noah", "Singh", "volunteer"),
]
TZ = ZoneInfo("America/Toronto")
TODAY = datetime.now(TZ).date()


def day(offset):
    return (TODAY + timedelta(days=offset)).isoformat()


def at(offset, hour, minute=0):
    """A time on the tenant's clock, as RFC 3339 in UTC."""
    local = datetime.combine(TODAY + timedelta(days=offset), time(hour, minute), TZ)
    return local.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")


# --- Zitadel: logins and access tokens ------------------------------------

def zitadel_user(admin, login, given, family):
    """The login, made if missing, with the demo password."""
    found = admin.call("POST", "/v2/users", {"queries": [
        {"userNameQuery": {"userName": login, "method": "TEXT_QUERY_METHOD_EQUALS"}}]})
    if found.get("result"):
        uid = found["result"][0]["userId"]
        admin.call("POST", f"/v2/users/{uid}/unlock", fail=False)
        admin.call("POST", f"/v2/users/{uid}/password", {
            "newPassword": {"password": PASSWORD, "changeRequired": False}})
        return uid
    return admin.call("POST", "/v2/users/human", {
        "username": login, "profile": {"givenName": given, "familyName": family},
        "email": {"email": login, "isVerified": True},
        "password": {"password": PASSWORD, "changeRequired": False}})["userId"]


def access_token(login_client, client_id, login):
    """Signs in as the web app does and returns the access token."""
    session = login_client.call("POST", "/v2/sessions", {"checks": {
        "user": {"loginName": login}, "password": {"password": PASSWORD}}})
    auth = Authorization(client_id)
    result = login_client.call("POST", f"/v2/oidc/auth_requests/{auth.auth_request()}", {
        "session": {"sessionId": session["sessionId"], "sessionToken": session["sessionToken"]}})
    return auth.tokens(result["callbackUrl"])["access_token"]


# --- Writ's API -----------------------------------------------------------

class Writ:
    def __init__(self, bearer):
        self.bearer = bearer

    def call(self, method, path, body=None, ok_codes=()):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(API + path, method=method, data=data, headers={
            "Authorization": "Bearer " + self.bearer, "Content-Type": "application/json",
            "Accept": "application/json"})
        try:
            with urllib.request.urlopen(req) as r:
                text = r.read()
                return json.loads(text) if text else {}
        except urllib.error.HTTPError as e:
            text = e.read().decode()
            if e.code in ok_codes:
                return {"error": e.code}
            sys.exit(f"{method} {path}: {e.code} {text}")


class Workspace:
    def __init__(self, writ, tenant):
        self.writ, self.id = writ, tenant["id"]

    def post(self, path, body=None):
        return self.writ.call("POST", f"/v1/tenants/{self.id}{path}", body if body is not None else {})

    def put(self, path, body):
        return self.writ.call("PUT", f"/v1/tenants/{self.id}{path}", body)

    def patch(self, path, body):
        return self.writ.call("PATCH", f"/v1/tenants/{self.id}{path}", body)

    def get(self, path):
        return self.writ.call("GET", f"/v1/tenants/{self.id}{path}")


def invite(ws, owner_writ, team_writs):
    """Invites each teammate and accepts as them; returns their user ids by email."""
    ids = {}
    for (email, _, _, role), writ in zip(TEAM, team_writs):
        made = ws.post("/invitations", {"email": email, "role": role, "send_email": False})
        writ.call("POST", "/v1/invitations/accept", {"token": made["token"]})
    for m in ws.get("/members")["data"]:
        ids[m["email"]] = m["user_id"]
    return ids


def person(ws, first, last, lang, email=None, phone=None, address=None, tags=(), fields=None):
    body = {"first_name": first, "last_name": last, "language": lang, "tag_ids": list(tags)}
    if email:
        body["emails"] = [email]
    if phone:
        body["phones"] = [{"number": phone, "kind": "mobile"}]
    if address:
        body["address"] = address
    if fields:
        body["fields"] = fields
    return ws.post("/people", body)["id"]


def addr(line1, city="Lakeview", postal="K0A 1B0"):
    return {"line1": line1, "city": city, "region": "ON", "postal_code": postal, "country": "CA"}


# --- Lakeview Constituency Office -----------------------------------------

OFFICE_PEOPLE = [
    # first, last, language, street, postal, tags, email consent, ward
    ("Marie", "Gagnon", "fr", "12 Rue des Érables", "K0A 1B0", ["Volunteer", "Newsletter"], "opted_in", "Ward 1"),
    ("Owen", "Clarke", "en", "48 Birch Avenue", "K0A 1B2", ["Newsletter"], "opted_in", "Ward 2"),
    ("Priya", "Nair", "en", "7 Harbour Street", "K0A 1B3", ["Volunteer"], "opted_in", "Ward 1"),
    ("Dev", "Sharma", "en", "7 Harbour Street", "K0A 1B3", ["Small business"], "not_asked", "Ward 1"),
    ("Sam", "Taylor", "en", "301 Lakeshore Road", "K0A 1B4", ["Seniors"], "opted_out", "Ward 3"),
    ("Jordan", "Lee", "en", "22 Mill Lane", "K0A 1B5", ["Newsletter", "Housing"], "opted_in", "Ward 2"),
    ("Élise", "Ouellet", "fr", "5 Chemin du Lac", "K0A 1B6", ["Seniors", "Newsletter"], "opted_in", "Ward 3"),
    ("Hamid", "Rahimi", "en", "90 Station Road", "K0A 1B7", ["Housing"], "not_asked", "Ward 2"),
    ("Grace", "Wong", "en", "14 Orchard Crescent", "K0A 1B8", ["Small business", "Newsletter"], "opted_in", "Ward 1"),
    ("Luc", "Bergeron", "fr", "33 Rue Principale", "K0A 1B9", ["Volunteer"], "opted_in", "Ward 3"),
    ("Fatima", "Haddad", "en", "61 Cedar Street", "K0A 1C0", ["Newsletter"], "opted_in", "Ward 2"),
    ("Tom", "MacLeod", "en", "8 Pine Ridge Drive", "K0A 1C1", ["Seniors"], "not_asked", "Ward 3"),
    ("Ana", "Ribeiro", "en", "8 Pine Ridge Drive", "K0A 1C1", ["Seniors", "Newsletter"], "opted_in", "Ward 3"),
    ("Kenji", "Watanabe", "en", "120 Front Street", "K0A 1C2", ["Small business"], "opted_in", "Ward 1"),
    ("Chloé", "Lavoie", "fr", "9 Rue du Moulin", "K0A 1C3", ["Newsletter"], "opted_in", "Ward 2"),
    ("Daniel", "Osei", "en", "45 Willow Way", "K0A 1C4", ["Housing", "Volunteer"], "opted_in", "Ward 1"),
    ("Rosa", "Martínez", "en", "17 Elm Court", "K0A 1C5", [], "not_asked", "Ward 2"),
    ("Isaac", "Cohen", "en", "250 King Street", "K0A 1C6", ["Newsletter"], "opted_in", "Ward 1"),
    ("Nadia", "Petrov", "en", "3 Spruce Lane", "K0A 1C7", ["Seniors"], "opted_in", "Ward 3"),
    ("Mathieu", "Côté", "fr", "41 Rue Champlain", "K0A 1C8", ["Small business", "Newsletter"], "opted_in", "Ward 2"),
    ("Aisha", "Bello", "en", "66 Maple Drive", "K0A 1C9", ["Volunteer", "Newsletter"], "opted_in", "Ward 1"),
    ("Liam", "O'Brien", "en", "12 Bay Street", "K0A 1E0", [], "opted_out", "Ward 2"),
    ("Mei", "Chen", "en", "88 Garden Road", "K0A 1E1", ["Newsletter"], "opted_in", "Ward 3"),
    ("Gabriel", "Roy", "fr", "27 Rue Laurier", "K0A 1E2", ["Housing"], "not_asked", "Ward 1"),
]

CASES = [
    # person index, topic, summary, status, assignee, due offset, agency, notes
    (0, "Passports", "Passport renewal delayed for travel in March", "open", "lea", 3, "Passport Program",
     ["Called the passport office; application is in final review.", "Constituent travels on the 14th. Asked for an urgent pickup."]),
    (1, "Benefits", "Old Age Security payment stopped after a move", "waiting", "sam", -2, "Service Canada",
     ["Sent the change-of-address form to Service Canada."]),
    (2, "Immigration", "Spousal sponsorship status update", "open", "lea", 10, "IRCC",
     ["Written consent on file. Inquiry sent through the MP channel."]),
    (4, "Benefits", "Disability tax credit form question", "open", "owner", -3, "Canada Revenue Agency",
     ["Explained Part A and Part B of the form."]),
    (5, "Housing", "Repairs not done in a rental building", "open", "owner", 7, "",
     ["Referred to the provincial tenant board; following up in a week."]),
    (6, "Benefits", "Canada Pension Plan survivor benefit", "waiting", "lea", 14, "Service Canada",
     ["Documents sent; Service Canada says 6 to 8 weeks."]),
    (7, "Immigration", "Work permit extension", "open", "owner", 2, "IRCC", []),
    (9, "Taxes", "Reassessment letter from the CRA", "closed", "sam", None, "Canada Revenue Agency",
     ["CRA corrected the reassessment. Constituent informed by phone."]),
    (10, "Employment Insurance", "EI claim on hold for missing record of employment", "open", "lea", -1, "Service Canada",
     ["Former employer has been asked for the record of employment."]),
    (12, "Passports", "Child's passport, one parent abroad", "closed", "lea", None, "Passport Program",
     ["Consent form from the other parent accepted. Passport issued."]),
    (15, "Housing", "Co-op housing waiting list", "open", "sam", 21, "", []),
    (18, "Benefits", "Guaranteed Income Supplement application", "open", "owner", 5, "Service Canada",
     ["Helped fill in the application at the office."]),
]

OFFICE_TASKS = [
    ("Call Marie Gagnon back about her passport", 0, "lea", 0),
    ("Send Owen Clarke the OAS address form", 1, "sam", -1),
    ("Prepare the seniors' information session", None, "owner", -1),
    ("Book the community hall for the town hall", None, "sam", 9),
    ("Thank-you note to the food bank volunteers", None, "owner", 1),
    ("Check on Hamid Rahimi's work permit", 7, "owner", 0),
]


def lakeview(owner, team):
    tenant = owner.call("POST", "/v1/tenants", {
        "name": "Lakeview Constituency Office", "kind": "office", "default_locale": "en",
        "time_zone": "America/Toronto", "province": "ON", "government_level": "federal"})
    ws = Workspace(owner, tenant)
    print("  workspace", tenant["name"])
    me = owner.call("GET", "/v1/me")
    users = invite(ws, owner, team)
    users["owner"] = me["id"]
    who = {"owner": me["id"], "sam": users[TEAM[0][0]], "lea": users[TEAM[1][0]]}

    tags = {n: ws.post("/tags", {"name": n})["id"] for n in
            ["Volunteer", "Newsletter", "Seniors", "Small business", "Housing", "Town hall 2026"]}
    ward = ws.post("/custom-fields", {"label": "Ward", "kind": "choice",
                                      "options": ["Ward 1", "Ward 2", "Ward 3"]})["id"]
    birthday = ws.post("/custom-fields", {"label": "Birthday", "kind": "date"})["id"]
    ws.post("/custom-fields", {"label": "Lawn sign", "kind": "yes_no"})

    people = []
    for i, (first, last, lang, street, postal, tag_names, consent, w) in enumerate(OFFICE_PEOPLE):
        email = f"{first.lower()}.{last.lower()}@example.ca".replace("é", "e").replace("'", "").replace("ô", "o").replace("í", "i")
        phone = f"+1613555{100 + i:04d}"
        pid = person(ws, first, last, lang, email, phone, addr(street, postal=postal),
                     [tags[t] for t in tag_names],
                     {ward: w, birthday: f"19{50 + i * 2}-{(i % 12) + 1:02d}-{(i % 27) + 1:02d}"})
        if consent != "not_asked":
            ws.post(f"/people/{pid}/consent", {
                "channel": "email", "status": consent,
                "source": "signup_form" if consent == "opted_in" else "email",
                "occurred_at": at(-30 + i, 10)})
        if i % 3 == 0:
            ws.post(f"/people/{pid}/consent", {"channel": "phone", "status": "opted_in", "source": "phone_call"})
        people.append(pid)
    print("  people", len(people))

    food_bank = ws.post("/organisations", {"name": "Lakeview Food Bank", "email": "info@foodbank.example.ca",
                                           "phone": "+16135550190", "website": "https://foodbank.example.ca",
                                           "notes": "Monthly community partner meeting."})["id"]
    seniors = ws.post("/organisations", {"name": "Lakeview Seniors Centre", "phone": "+16135550191"})["id"]
    ws.post(f"/people/{people[0]}/organisations", {"organisation_id": food_bank, "role": "Volunteer coordinator"})
    ws.post(f"/people/{people[20]}/organisations", {"organisation_id": food_bank, "role": "Board member"})
    ws.post(f"/people/{people[6]}/organisations", {"organisation_id": seniors, "role": "Member"})
    ws.post(f"/people/{people[2]}/relationships", {"person_id": people[3], "role": "partner"})
    ws.post(f"/people/{people[11]}/relationships", {"person_id": people[12], "role": "partner"})

    topics = {n: ws.post("/case-topics", {"name": n})["id"] for n in
              ["Passports", "Immigration", "Benefits", "Taxes", "Employment Insurance", "Housing"]}
    for p, topic, summary, status, assignee, due, agency, notes in CASES:
        body = {"person_id": people[p], "summary": summary, "topic_id": topics[topic],
                "assignee_id": who[assignee], "consent_to_act": "written", "consent_to_act_on": day(-20)}
        if due is not None:
            body["due_on"] = day(due)
        if agency:
            body["agency"] = agency
        case = ws.post("/cases", body)
        for n in notes:
            ws.post(f"/cases/{case['id']}/notes", {"body": n})
        if status != "open":
            ws.patch(f"/cases/{case['id']}", {"status": status})
    print("  cases", len(CASES))

    for title, p, assignee, due in OFFICE_TASKS:
        body = {"title": title, "assignee_id": who[assignee], "due_on": day(due)}
        if p is not None:
            body["person_id"] = people[p]
        ws.post("/tasks", body)
    for p, kind, summary, ago in [(0, "call", "Called about the passport timeline", 1),
                                  (1, "visit", "Came to the office with the OAS letter", 3),
                                  (5, "email", "Sent photos of the repairs needed", 2),
                                  (20, "meeting", "Food bank partnership meeting", 6),
                                  (6, "letter", "Thank-you letter for the seniors' session", 9)]:
        ws.post(f"/people/{people[p]}/activities", {"kind": kind, "summary": summary, "occurred_at": at(-ago, 11)})

    newsletter = ws.post("/lists", {"name": "Newsletter subscribers",
                                    "filter": {"consent": {"channel": "email", "status": "opted_in"}, "has_email": True}})["id"]
    ws.post("/lists", {"name": "French speakers", "filter": {"language": "fr"}})
    ws.post("/lists", {"name": "Seniors in Ward 3", "filter": {"tag_ids": [tags["Seniors"]],
                                                                "fields": [{"field_id": ward, "value": "Ward 3"}]}})
    volunteers = ws.post("/lists", {"name": "Volunteers", "filter": {"tag_ids": [tags["Volunteer"]]}})
    ws.put(f"/lists/{volunteers['id']}/assignees", {"user_ids": [users[TEAM[2][0]]],
                                                    "version": volunteers["assignees_version"]})

    ws.put("/mail-settings", {"from_name": "Lakeview Constituency Office", "reply_to": "office@lakeview.example.ca",
                              "postal_address": "100 Main Street, Lakeview ON K0A 1B0"})
    ws.post("/mail-templates", {"name": "Monthly update",
                                "en": {"subject": "Your monthly update from Lakeview", "body": "Hello,\n\nHere is what is new in Lakeview this month.\n\n"},
                                "fr": {"subject": "Votre bulletin mensuel de Lakeview", "body": "Bonjour,\n\nVoici les nouvelles de Lakeview ce mois-ci.\n\n"}})
    sent = ws.post("/mailings", {"name": "Town hall invitation", "list_id": newsletter,
                                 "en": {"subject": "You're invited: Lakeview town hall",
                                        "body": "Hello,\n\nJoin us for a town hall at the community centre on Saturday at 10 a.m. Bring your questions about federal programs and services.\n\nSee you there."},
                                 "fr": {"subject": "Invitation : assemblée publique de Lakeview",
                                        "body": "Bonjour,\n\nJoignez-vous à nous pour une assemblée publique au centre communautaire samedi à 10 h. Apportez vos questions sur les programmes et services fédéraux.\n\nAu plaisir de vous y voir."}})
    ws.post(f"/mailings/{sent['id']}/send")
    sched = ws.post("/mailings", {"name": "Tax season reminders",
                                  "en": {"subject": "Free tax clinics in Lakeview", "body": "Hello,\n\nFree tax clinics start next month for people with modest incomes.\n"},
                                  "fr": {"subject": "Comptoirs d'impôts gratuits à Lakeview", "body": "Bonjour,\n\nLes comptoirs d'impôts gratuits commencent le mois prochain pour les personnes à revenu modeste.\n"}})
    ws.post(f"/mailings/{sched['id']}/schedule", {"send_at": at(6, 9)})
    ws.post("/mailings", {"name": "Seniors' information session", "list_id": newsletter,
                          "en": {"subject": "Information session on benefits for seniors", "body": "Hello,\n\nOur office is holding an information session on OAS, GIS and CPP.\n"}})

    form = ws.post("/signup-forms", {"name": "Newsletter signup", "ask_phone": True, "tag_ids": [tags["Newsletter"]], "status": "open",
                                     "en": {"title": "Get news from Lakeview", "intro": "A short monthly update on services and events in Lakeview.", "thanks": "Thank you! Check your email to confirm."},
                                     "fr": {"title": "Recevez les nouvelles de Lakeview", "intro": "Un court bulletin mensuel sur les services et les événements à Lakeview.", "thanks": "Merci! Vérifiez vos courriels pour confirmer."}})
    ws.put("/automatic-messages/welcome", {"enabled": True,
                                            "en": {"subject": "Welcome to Lakeview's updates", "body": "Thank you for signing up. You will hear from us once a month."},
                                            "fr": {"subject": "Bienvenue au bulletin de Lakeview", "body": "Merci de votre inscription. Vous aurez de nos nouvelles une fois par mois."}})

    ws.post("/social-accounts/connect", {"code": f"demo-{ws.id}", "redirect_uri": "http://localhost:3000/en/app/inbox"})
    accounts = ws.get("/social-accounts")["data"]
    page = next(a for a in accounts if a["platform"] == "facebook")
    posted = ws.post("/social-posts", {"account_id": page["id"], "scheduled_for": at(2, 12),
                                       "text": "Our office is open Saturday morning for passport and benefits questions. No appointment needed."})
    ws.post(f"/social-posts/{posted['id']}/submit")
    ws.post(f"/social-posts/{posted['id']}/approve")
    waiting = ws.post("/social-posts", {"account_id": page["id"], "scheduled_for": at(4, 17),
                                        "text": "Thank you to everyone who came to the town hall! Questions we did not get to will be answered by email."})
    ws.post(f"/social-posts/{waiting['id']}/submit")
    ws.post("/social-posts", {"account_id": page["id"], "text": "Draft: tax clinic dates and places."})
    print("  email, form, social:", form["key"] if "key" in form else "ok")
    return ws


# --- Green Streets Alliance -----------------------------------------------

ALLIANCE_PEOPLE = [
    ("Zoe", "Fraser", "en"), ("Rahul", "Mehta", "en"), ("Camille", "Dubois", "fr"), ("Ethan", "Park", "en"),
    ("Amara", "Nwosu", "en"), ("Julien", "Pelletier", "fr"), ("Sofia", "Rossi", "en"), ("Ben", "Whitehorse", "en"),
    ("Hana", "Kim", "en"), ("Olivier", "Gauthier", "fr"), ("Maya", "Goldberg", "en"), ("Yusuf", "Ali", "en"),
]


def alliance(owner, team):
    tenant = owner.call("POST", "/v1/tenants", {
        "name": "Green Streets Alliance", "kind": "advocacy", "default_locale": "en",
        "time_zone": "America/Toronto", "province": "ON"})
    ws = Workspace(owner, tenant)
    print("  workspace", tenant["name"])
    invite(ws, owner, team)
    tags = {n: ws.post("/tags", {"name": n})["id"] for n in ["Member", "Tree planting", "Petition signer"]}
    people = []
    for i, (first, last, lang) in enumerate(ALLIANCE_PEOPLE):
        email = f"{first.lower()}.{last.lower()}@example.com"
        pid = person(ws, first, last, lang, email, f"+1416555{150 + i:04d}",
                     addr(f"{10 + i * 7} Queen Street", city="Toronto", postal=f"M5V 1A{i % 10}"),
                     [tags["Member"]] if i < 8 else [])
        ws.post(f"/people/{pid}/consent", {"channel": "email", "status": "opted_in", "source": "signup_form"})
        people.append(pid)

    ws.put("/mail-settings", {"from_name": "Green Streets Alliance", "reply_to": "hello@greenstreets.example.com",
                              "postal_address": "55 Spadina Avenue, Toronto ON M5V 2H8"})
    petition = ws.post("/petitions", {
        "title_en": "More trees on every Toronto street", "title_fr": "Plus d'arbres dans chaque rue de Toronto",
        "statement_en": "We ask the city to plant 10,000 street trees by 2028, starting with the neighbourhoods with the least shade.",
        "statement_fr": "Nous demandons à la ville de planter 10 000 arbres de rue d'ici 2028, en commençant par les quartiers les moins ombragés.",
        "addressed_to": "Toronto City Council", "goal": 1000, "show_count": True, "ask_postal_code": True,
        "ask_comment": True, "tag_ids": [tags["Petition signer"]], "closes_at": at(45, 23, 59)})
    ws.post(f"/petitions/{petition['id']}/open")

    yearly = ws.post("/membership-types", {"name_en": "Annual member", "name_fr": "Membre annuel", "term_months": 12, "price_cents": 2500})["id"]
    ws.post("/membership-types", {"name_en": "Lifetime member", "name_fr": "Membre à vie", "term_months": None, "price_cents": 25000})
    for i, pid in enumerate(people[:8]):
        start = TODAY - timedelta(days=[20, 90, 200, 340, 355, 60, 400, 10][i])
        paid_by = ["etransfer", "cheque", "cash", "etransfer", "other", "etransfer", "cash", "later"][i]
        body = {"person_id": pid, "type_id": yearly, "paid_by": paid_by}
        if paid_by != "later":  # a payment still to come has no start or amount yet
            body |= {"starts_on": start.isoformat(), "amount_cents": 2500}
        ws.post("/memberships", body)

    planting = ws.post("/volunteer-skills", {"name_en": "Tree planting", "name_fr": "Plantation d'arbres"})["id"]
    ws.post("/volunteer-skills", {"name_en": "Door-to-door", "name_fr": "Porte-à-porte"})
    shift = ws.post("/shifts", {"title_en": "Spring tree planting", "title_fr": "Plantation d'arbres du printemps",
                                "description_en": "Gloves and shovels provided.", "description_fr": "Gants et pelles fournis.",
                                "place": "Trinity Bellwoods Park, north gate", "starts_at": at(5, 9), "ends_at": at(5, 13),
                                "spots": 12, "skill_ids": [planting], "public": True})
    for pid in people[:5]:
        ws.post(f"/shifts/{shift['id']}/signups", {"person_id": pid})
    ws.post("/shifts", {"title_en": "Petition table at the farmers' market", "title_fr": "Kiosque de pétition au marché",
                        "place": "Wychwood Barns", "starts_at": at(9, 8), "ends_at": at(9, 12), "spots": 4, "public": False})
    for pid, ago, minutes in [(people[0], 12, 180), (people[1], 12, 180), (people[3], 26, 240)]:
        ws.post("/volunteer-hours", {"person_id": pid, "worked_on": day(-ago), "minutes": minutes, "note": "Fall clean-up"})
    print("  petition, memberships, shifts")
    return ws


def main():
    admin = Client(token("seed.pat"))
    login_client = Client(token("login-client.pat"))
    client_id = web_client_id(admin)
    zitadel_user(admin, *OWNER)
    for email, given, family, _ in TEAM:
        zitadel_user(admin, email, given, family)
    owner = Writ(access_token(login_client, client_id, OWNER[0]))
    team = [Writ(access_token(login_client, client_id, t[0])) for t in TEAM]
    for w in team:
        w.call("GET", "/v1/me")  # provisions the user in Writ

    have = {t["name"] for t in owner.call("GET", "/v1/tenants")["data"]}
    for name, build in [("Lakeview Constituency Office", lakeview), ("Green Streets Alliance", alliance)]:
        if name in have:
            print("  kept", name)
        else:
            build(owner, team)
    print(f"\nLog in at http://localhost:3000/en/login as {OWNER[0]}, password {PASSWORD}")


if __name__ == "__main__":
    main()
