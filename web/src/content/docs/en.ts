import type { Doc, DocSlug } from "./nav";

// The documentation in English. Name buttons and pages as the app does
// (messages/en.json), and describe only what is built.

export const en: Record<DocSlug, Doc> = {
  quickstart: {
    title: "Quickstart",
    description: "From your invitation to your first list of people.",
    body: `
After this guide you will be signed in, your people will be in Writ, and your team will be on its way.
> **Writ is in development** Workspaces are opened with each organisation as it joins. Not on Writ yet? [Sign up](/signup).
## Before you begin
- The invitation Writ sent to your email address.
- A phone, or a device that supports passkeys, for the second step of signing in.
- A spreadsheet of your contacts, if you have one, saved as a CSV file.
## Set up Writ
1. **Sign in** Open the link in your invitation. Create your account with the same email address, and choose a second step. See [Signing in](/docs/sign-in).
2. **Look around** The Overview shows what needs doing today. New workspaces have a getting-started checklist there too.
3. **Add your people** Add one person in Contacts, or [import a spreadsheet](/docs/import).
4. **Invite your team** In Settings, under Team, invite people and choose what each can do. See [Invite your team](/docs/team).
## Next steps
- Group people with [lists and tags](/docs/lists).
- Open your first case in [Casework](/docs/casework).
- Write to your supporters in [Send an email](/docs/email).
`,
  },
  workspace: {
    title: "Your workspace",
    description: "One private space for your organisation, and how to make it yours.",
    body: `
Everything your organisation keeps in Writ is in its workspace. No other organisation can see it.
## Kinds of workspace
Each workspace has a kind, chosen when it is made. The kind decides which features it has, and it can't be changed later.
| Kind | Also has |
| Constituency office | The features every workspace has |
| Campaign | Petitions |
| Advocacy group | Petitions, memberships, volunteer shifts, payments |
| Charity | Petitions, memberships, volunteer shifts, payments |
| Business | Payments |
> **Office and campaign data never mix** A campaign workspace refuses files exported from an office.
## Make it yours
In Settings, owners and admins can:
- Set the **time zone**. It decides when today begins and when scheduled emails go out.
- Choose which **sections** the menu shows. Hiding one only tidies the menu.
- Add **custom fields**, to record what matters to you about a person.
- Rename **tags** and **case topics**.
## More than one workspace
If you belong to several, switch between them with the workspace menu at the top of the screen.
`,
  },
  team: {
    title: "Invite your team",
    description: "Add people, and choose what each can do.",
    body: `
Owners and admins invite people. Each joins with one of four roles.
## Roles
| Role | Can |
| Owner | Everything, including billing and the activity log |
| Admin | Manage the team, settings and data; send emails; import and export |
| Staff | Work with people, cases and messages; write emails and posts for approval |
| Volunteer | See only the lists they are given |
## Send an invitation
1. **Open Settings** Go to Team.
2. **Invite someone** Enter their email address and choose a role.
3. **They accept** They sign in with that same address. The link works once, and it expires.
## Change or remove someone
Change a role or remove a person from the same page. It takes effect right away, and their lists and open tasks are freed for someone else.
> **There is always an owner** The last owner can't leave or be removed. Make someone else an owner first.
`,
  },
  import: {
    title: "Import your contacts",
    description: "Bring in a spreadsheet. Check it first, and undo it after if you need to.",
    body: `
Owners and admins can import a CSV file of up to 10,000 rows and 5 MB. Excel, Google Sheets and Numbers can all save one.
## Import a file
1. **Choose the file** In Contacts, select Import.
2. **Match the columns** Tell Writ which column is the name, the email, the phone and so on.
3. **Check the preview** Writ shows what it will add and which rows it can't read. Nothing is saved yet.
4. **Import** All the rows go in together, or none do.
## Undo an import
Open the import again and undo it. The people it added are taken out.
## Rows Writ skips
- Rows with a value Writ can't read, such as an email address with no @.
- People who asked to be erased. An import can't bring them back.
>! **Check for duplicates after** Writ suggests people who look the same, on their page. See [People and households](/docs/contacts).
`,
  },
  contacts: {
    title: "People and households",
    description: "Everyone you know, and how they are connected.",
    body: `
Contacts holds one record for each person, with everything your team knows about them.
## Find someone
Search by name, email or phone, or filter by tag and language.
## What a record holds
- Names, the language they prefer, and up to five emails and five phone numbers.
- Their address. People at the same address are a **household**.
- [Tags](/docs/lists), and your own custom fields.
- [Consent](/docs/consent), cases, conversations and a timeline of what has happened.
## Organisations and relationships
Link a person to the organisations they belong to, with their role there. Link people to each other too, such as a spouse or a colleague.
## Merge duplicates
1. **Open the person** Writ suggests records that look like the same person.
2. **Compare them** Choose the record to keep.
3. **Merge** The other's details, consent and cases move over. A merge can't be undone.
## Delete someone
Deleting can be undone right away. To erase a person for good at their request, see [Privacy and your data](/docs/privacy-data).
`,
  },
  lists: {
    title: "Lists and tags",
    description: "Group people, and let the groups keep themselves up to date.",
    body: `
A **tag** is a label you put on a person. A **list** is a saved search that updates itself.
## Make a list
1. **Open Lists** In Contacts, select All lists, then Make a list.
2. **Choose who is in it** Use tags, language, consent, city, postal code, your custom fields, or whether they have an email or a phone.
3. **Name it** People join and leave the list by themselves as their details change.
## Use a list
- Send [an email](/docs/email) to it.
- Export it, if you are an owner or admin.
- Give it to a volunteer, who then sees only the people on it.
## Tidy up tags
Owners and admins rename or delete tags in Settings, under Tags.
`,
  },
  consent: {
    title: "Consent",
    description: "Know who said yes, to what, and when.",
    body: `
Writ keeps consent for each person and each channel: email, texts, phone and mail. Nothing is ever overwritten, so you can always show where a yes came from.
## Record a change
1. **Open the person** Find Consent on their page.
2. **Record a change** Choose the channel, what they said, how, and when.
3. **Add a note** Optional, such as "at the town hall".
## What Writ records for you
- A yes, when someone confirms a [signup form](/docs/signup-forms).
- A no, when someone unsubscribes from an email.
## Who gets your emails
An email goes only to people who opted in, unless an owner or admin changes that for the mailing. People who opted out never get one.
> **Your responsibility** Writ helps you keep records for Canada's Anti-Spam Legislation. It doesn't give legal advice.
`,
  },
  tasks: {
    title: "Tasks and activities",
    description: "What to do next, and what has been done.",
    body: `
## Tasks
A task has a title, someone to do it, and a day it is due. Find the team's in Tasks, and a person's on their page. Your own overdue and due tasks show on the Overview.
1. **Add a task** Say what to do.
2. **Choose who it's for** It's yours unless you pick someone else.
3. **Mark it done** Writ keeps who did it, and when.
## Activities
Log a call, meeting, visit, email, letter or note on a person's page, with one line saying what happened.
## The timeline
Each person's timeline brings together activities, cases, emails sent, consent and conversations, newest first. Each teammate sees only what their role allows.
`,
  },
  casework: {
    title: "Casework",
    description: "Follow a request from the first call to the answer.",
    body: `
A case is one person's request for help. It has a number, a topic, someone in charge and a history.
## Open a case
1. **Start from the person** Open a case from their page, or from Casework.
2. **Describe it** Add a topic, the agency involved, and a due date if there is one.
3. **Assign it** Choose who looks after it.
4. **Record consent to act** Note that the person allows you to speak for them.
## Keep it moving
A case is **open**, **waiting** or **closed**. Use Needs attention to see the ones that are overdue or have been quiet for 14 days.
## Documents
Add PDFs and photos of up to 5 MB. Each is scanned for malware before anyone can open it.
## Email on a case
Forward an email to your workspace's Writ address. Put the number in the subject, like **[Case #12]**, and it files itself. Without a number, it waits in Forwarded email for you to file.
`,
  },
  email: {
    title: "Send an email",
    description: "Write once, in English, French or both, and send to the right people.",
    body: `
Staff write mailings. Owners and admins send them.
## Before your first email
In Email, an owner or admin sets the sender: the name people see, where replies go, and your postal address. Every email includes it, with an unsubscribe link.
## Write and send
1. **Start a mailing** In Email, select New mailing, or start from a template.
2. **Write it** In English, French or both. Each person gets the one they prefer.
3. **Choose who gets it** Everyone, or one of your [lists](/docs/lists). Writ shows how many people that is.
4. **Send it, or schedule it** Pick now, or a day and time.
## Try two subjects
For 1,000 people or more, Writ can send two subject lines to a small group first. The rest get the one that did better, or the one you choose.
## See how it went
A mailing's page shows how many emails arrived and how many didn't. Writ doesn't count who opened it.
`,
  },
  "automatic-messages": {
    title: "Automatic messages",
    description: "The emails that send themselves.",
    body: `
Automatic messages are off until an owner or admin turns them on, in Email.
## What Writ can send
| Message | When |
| Welcome | Someone confirms one of your signup forms |
| Birthday | On a date you keep in a custom field |
| Quiet case | To the teammate in charge, after 14 days with no news |
| Membership ending | 30 days before the last day, and on it |
Memberships are for advocacy groups and charities.
## Good manners, built in
- Only people who opted in get a welcome, birthday or membership message.
- Each is sent once for each occasion.
- They go out between 9 a.m. and 8 p.m., in your time zone.
- Each has an unsubscribe link.
`,
  },
  "signup-forms": {
    title: "Signup forms",
    description: "A page where people ask to hear from you.",
    body: `
Each form has its own page in English and French. You can also put it on your website.
## Make a form
1. **Create it** In Signup forms, select New form.
2. **Write the page** Add a title, an introduction, a picture and a thank-you message.
3. **Choose tags** Everyone who signs up gets them.
4. **Open it** Share the link, or copy the code for your website.
## What happens when someone signs up
Writ emails them a link. When they select it, they are added to Contacts and their consent is recorded. If they were already there, their details don't change.
>! **Why confirm?** It keeps out typos and addresses that belong to someone else, and gives you a clear record of consent.
`,
  },
  inbox: {
    title: "Social inbox",
    description: "Facebook and Instagram messages and comments in one place.",
    body: `
## Connect an account
1. **Open the Inbox** Select Connected accounts. You need to be an owner or admin.
2. **Sign in to Facebook** Choose the Pages and Instagram accounts to connect.
3. **Wait for a message** New messages and comments arrive by themselves.
## Answer people
Facebook and Instagram let you answer a private message for 24 hours after the person last wrote. Link the conversation to a person, so it joins their timeline.
## Auto-replies
In Auto-replies, owners and admins set an instant reply for someone's first message, and an away message for outside your office hours. A conversation gets one at most each day, and stays unread for your team.
## If an account stops working
Writ tells you when an account needs connecting again, usually after a password change. Connect it the same way as the first time.
`,
  },
  posts: {
    title: "Scheduled posts",
    description: "Write it, have it approved, and let it go out on time.",
    body: `
## Write a post
1. **Start a post** In Scheduled posts, select Write a post.
2. **Choose the account** A Facebook Page or an Instagram account you have connected.
3. **Add pictures** Up to ten, each described for people who can't see it. Instagram needs at least one.
4. **Pick a time and submit it** It waits for approval.
## Approve a post
An owner or admin approves it, or sends it back with a note. Any change after that means it is approved again.
> **Location removed** Writ takes the location out of every picture before it is kept.
`,
  },
  volunteers: {
    title: "Volunteers and shifts",
    description: "Give volunteers what they need, and plan who comes when.",
    body: `
## Volunteers on your team
Invite a volunteer from Volunteers, then give them a list. They see the people on it, and nothing else.
## Shifts
Shifts are for advocacy groups and charities.
1. **Add a shift** In Shifts, set the title, the place, the times and how many people you need.
2. **Make it public** Share its page, and people sign up themselves. They confirm by email.
3. **Or sign people up** Add anyone from your contacts.
4. **Mark who came** Their hours are added for you.
## Skills and hours
Keep each person's skills and when they are free on their page. Hours given outside a shift can be logged there too.
`,
  },
  memberships: {
    title: "Memberships",
    description: "Members, terms and renewals, for advocacy groups and charities.",
    body: `
## Set up your types
An owner or admin makes a type for each kind of membership: how long it lasts, from 1 to 24 months or for life, and its price if it has one.
## Add a member
1. **Add a membership** From Memberships, or from the person's page.
2. **Choose the type** And the day it starts.
3. **Record the payment** Enter it by hand, or send [a payment link](/docs/payments). The membership starts once it is paid.
## Renewals
The Overview counts the memberships that are ending and those that have lapsed. Turn on the reminder in [Automatic messages](/docs/automatic-messages), and members hear from you before theirs ends.
`,
  },
  petitions: {
    title: "Petitions",
    description: "Collect signatures you can stand behind.",
    body: `
Petitions are for campaigns, advocacy groups and charities.
## Start a petition
1. **Write it** In Petitions, select New petition. Say what you ask and who it is addressed to, in English, French or both.
2. **Choose what it asks for** A goal, a postal code and a comment are all optional.
3. **Open it** An owner or admin opens it. Share its page, or put it on your website.
> **The text is fixed** Once someone signs, the words can't change, so people always signed what you show.
## How signing works
Each person confirms by email before their signature counts. They join your contacts, but hear from you only if they ticked the box to be kept informed.
## Deliver it
Print the signature sheet. Writ records who printed it in the activity log.
`,
  },
  payments: {
    title: "Payments",
    description: "Ask for a payment with a link, through your own Helcim account.",
    body: `
Payments are for advocacy groups, charities and businesses. The money goes straight to your Helcim account, and Writ never sees card numbers.
## Connect Helcim
An owner makes an API token in Helcim and pastes it in Settings, under Payments. The steps are on that page.
## Ask for a payment
1. **Make a link** In Payments, set the amount, what it's for, and whether it is paid once or every month.
2. **Choose the person** Optional. It links the payment to their record.
3. **Send the link** It works for 24 hours. People pay by card, on a page in their language.
## Monthly payments
A monthly link takes the first month on the page. Helcim keeps the card and takes the same amount each month after that, and each month shows in Payments. A one-month membership's link is monthly, and each payment adds a month.
To stop them, select Stop monthly payments beside the payment, or cancel the membership they pay for. People who want to stop contact you. Monthly payments cancelled in Helcim stop in Writ too.
## Refunds
Refunds are made in your Helcim account. Writ doesn't show them yet.
> **Not a tax receipt** Writ doesn't issue official donation receipts.
`,
  },
  "sign-in": {
    title: "Signing in",
    description: "Your password, your second step, and what to do if you lose them.",
    body: `
Everyone signs in with two steps, or with a passkey.
## Choose a second step
| Method | What it is |
| Passkey | Your fingerprint, face or device PIN. It replaces the password too |
| Authenticator app | A six-digit code from an app on your phone |
| Security key | A small key you plug in or tap |
## Manage your sign-in
In Settings, open Your sign-in to add or remove methods. Writ asks who you are first. You can't remove the last one.
>! **Add a second method** If you lose your phone, you can still get in.
## Forgotten password
1. **Select Forgot your password** On the sign-in page.
2. **Check your email** Open the link Writ sends.
3. **Choose a new password** Then sign in with it, and your second step.
## Locked out
Five wrong passwords or codes lock the account. [Contact us](/contact) to unlock it.
`,
  },
  "privacy-data": {
    title: "Privacy and your data",
    description: "Where your data lives, who sees it, and how to answer a request.",
    body: `
## Where it lives
Writ is built to keep your data in Canada. Each organisation's data is separated from every other's in the database itself. See our [privacy policy](/privacy).
## When someone asks what you hold
1. **Open the person** In Contacts.
2. **Make an access report** An owner or admin gathers everything on one page.
3. **Print or save it** Writ records that it was made.
## When someone asks to be erased
Delete the person, then [contact us](/contact) to erase them for good. A later import can't bring them back.
## Exports
Owners and admins can export people as a CSV file. Only the person who asked for it can download it, for 24 hours.
## The activity log
Owners see who did what, and when, in Settings. Nobody can change it or delete from it.
`,
  },
  troubleshooting: {
    title: "Troubleshooting",
    description: "Fixes for the most common problems.",
    body: `
## I can't see a section
Your role may not include it, your kind of workspace may not have it, or it may be hidden. An owner or admin can check in Settings, under Sections.
## My invitation doesn't work
It may have expired or been used already, or you may be signed in with a different address. Ask for a new one.
## Someone didn't get my email
- They may have opted out, or never opted in. Check [Consent](/docs/consent) on their page.
- Their address may have bounced, or they marked an email as spam.
- They may have more than one address. Writ writes to the main one.
## I can't answer a message
Facebook and Instagram allow a private answer only for 24 hours after the person last wrote.
## My import skipped rows
The preview says why for each row. See [Import your contacts](/docs/import).
## Still stuck?
[Contact us](/contact) with the page you were on and the reference shown with the error.
`,
  },
};
