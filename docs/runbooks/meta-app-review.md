# Meta App Review: the submission pack

What to paste, record and check to get Writ's Meta app through App
Review, so customers who have no role on the app can connect their
Facebook Pages and Instagram accounts. Written 2026-12-23 from Meta's
documentation (sources at the end) and Writ's code. **Nothing has been
submitted.**

A person records the screens, answers Meta's questions about the company
and presses Submit. Use fictional content only. Never put the app
secret, a token or the reviewer's password in this file, an issue or a
recording.

## Before submitting

Meta rejects the whole submission if it cannot open and test the app.

- [ ] **Business Verification is approved.** Meta requires it for
      Advanced Access, and its data handling questions appear only after
      it. Meta's pages do not say whether Submit works while it is
      pending. Preparing and recording do not have to wait for it.
- [ ] **Writ is running at a public address** for the whole review (Meta
      says about a week). Staging is off outside office hours, or off
      entirely; it must stay on, day and night, until Meta decides.
- [ ] **A reviewer can sign in.** See "The reviewer's account".
- [ ] **App settings → Basic is filled in:** a 1024 x 1024 icon without
      Meta's logos, contact email, category, privacy policy URL
      (`/en/privacy`), terms, data deletion instructions URL
      (`/en/data-deletion`), and App Purpose set to **Clients** (other
      organisations use Writ).
- [ ] **The legal pages have no blanks.** The company's legal name,
      address and privacy email are still empty in
      web/src/content/legal/facts.ts, and a lawyer has not reviewed them.
- [ ] **One successful API call per permission, within 30 days of
      submitting.** "Request advanced access" stays grey until Meta logs
      one, which can take two days. Making the recordings through Writ
      makes most of these calls.
- [ ] **Meta's rules on political and government Pages are checked.** Its
      Platform Terms and Developer Policies do not bar them from a tool
      like Writ, but its Community Standards were not read for this pack.
      The Platform Terms do forbid using Meta's data to decide
      eligibility for government benefits or immigration status, or for
      surveillance. An office's casework comes close to this: ask the
      lawyer.

## Gaps to settle first

Found while comparing Meta's requirements with what Writ does.

1. **Instagram has never run against Meta.** Every permission needs a
   recording and a real call, and four of the twelve are Instagram's.
   **Submit Facebook first**, then Instagram. "Connect a Facebook Page"
   asks for the eight Facebook permissions only (decision 0099); set
   `meta.instagram = false` in Terraform until Instagram is approved,
   because a Live app may ask only for approved permissions. That leaves
   recordings A to D.
2. **`business_management` may be refused.** Writ asks for it so that
   Pages owned by a business portfolio are listed; it calls nothing in
   the Business Manager API. Meta often rejects permissions an app does
   not need. Test connecting a portfolio-owned Page without it. If the
   Page is listed, remove the permission; if not, keep the text below.
3. **`pages_read_engagement` has a weak demonstration.** Meta wants to see
   a Page post's content shown in the app. Writ reads the Page's name and
   id, and Meta lists the permission as a dependency of
   `pages_manage_posts`. The text says so. If it is refused, showing the
   Page's own post above its comments would be a real use.
4. **`pages_manage_posts` asks to see a post created, edited and
   deleted.** Writ publishes; it does not edit or delete a post on
   Facebook. The text says so. If it is refused, deleting a published
   post from Writ is the smallest addition.
5. **Live comments may need the app Live.** A real comment reaches Writ
   only by webhook, and Meta's dashboard says an unpublished app gets
   only test webhooks. But Meta's submission guide says to go Live after
   the review, and that a Live app can ask only for approved permissions,
   even from people with a role. Try it before recording: connect the
   test Page while in Development mode, switch to Live, and comment from
   the tester's account. If nothing arrives, the way out is to read
   comments from the Graph API too, which is a code change.

## The reviewer's account

Meta tests with its own Facebook accounts, and asks for one test user of
an app that has its own login. Never give a personal account.

- Create one Writ account for the review, with an address the team
  controls, in one workspace holding only fictional data. Make it an
  **admin**: that is enough to connect accounts, reply and approve posts,
  and cannot reach billing.
- Writ requires a second step. Choose an **authenticator app**, and give
  Meta the setup key beside the password, so any reviewer can add it to
  their own app. Do not turn the second step off. Passkeys and security
  keys cannot be shared.
- Type the address, password and setup key only into Meta's form. Keep
  them in the team's password manager.
- When the review ends, remove the member and lock the account.

### Testing instructions (paste into "App Verification")

> Writ is a web application where organisations in Canada manage their
> contacts and answer people who write to them. Facebook Login is used
> only to connect a Page or Instagram account, not to sign in to Writ.
>
> 1. Go to [ADDRESS]/en and choose Log in. Use the email address and
>    password provided. When asked for a code, add the setup key provided
>    to any authenticator app and enter the six-digit code.
> 2. Open Inbox, then Connected accounts, and choose Connect a
>    Facebook Page. Choose a Page you manage and allow the permissions. You
>    return to Writ and the Page is listed as connected.
> 3. From another Facebook account, send the Page a message. It appears in
>    Inbox. Open it, write a reply and choose Send reply. The reply
>    arrives in Messenger.
> 4. From that other account, comment on a post on the Page. It appears in
>    Inbox under Comments. Open it to reply in public, hide or delete it.
> 5. Open Posts and choose Write a post. Choose the Page, write some text
>    and choose Save draft. Open the draft, choose Approve, then Approve
>    and publish. The post appears on the Page.
> 6. In Connected accounts, Disconnect stops Writ receiving anything new.

Leave out any step whose permissions are not in the submission.

## Recordings

Record at 1080p or better, in English, with the browser full screen, a
large pointer and no sound. Start every recording **logged out of Writ**
and show the whole Facebook dialog, including the permission being
allowed. Add short captions. Record the action happening; Meta does not
accept screenshots of messages being sent. Check that no real person's
name, message or notification is visible.

You need the test Page, an admin of the Page, and a second Facebook
account to write as a member of the public (a second browser window).

| Recording | Covers | What it shows |
|---|---|---|
| A. Connect | `pages_show_list`, `pages_manage_metadata`, `business_management`, `pages_read_engagement` | Log in to Writ. Inbox, Connected accounts, Connect a Facebook Page. Choose the Page, allow everything. Back in Writ, the Page is listed by name. Then send it a message and show it arriving, which is the webhook subscription at work. |
| B. Messages | `pages_messaging`, Business Asset User Profile Access | Connect as in A. The second account writes to the Page in Messenger. The conversation appears in Writ with the person's name. Send a reply. Switch to Messenger and show it arriving. |
| C. Comments | `pages_read_user_content`, `pages_manage_engagement` | Connect as in A. The second account comments on a post. It appears in Writ under Comments. Reply in public and show the reply on Facebook. Hide the comment, show it again, then delete it, looking at Facebook each time. |
| D. Posts | `pages_manage_posts`, `pages_read_engagement` | Connect as in A. Write a post with a picture, save the draft, approve and publish. Show it on the Page. |
| E. Instagram messages | `instagram_basic`, `instagram_manage_messages` | Choose Connect Facebook and Instagram, with a Page that has a linked Instagram account, and choose that account in the dialog. Writ lists it by name. The second account sends a direct message; reply from Writ; show it in Instagram. |
| F. Instagram posts | `instagram_content_publish` | Connect as in E. Write a post with a picture for the Instagram account, approve and publish. Show it in the Instagram feed. |
| G. Instagram comments | `instagram_manage_comments` | Connect as in E. Comment from the second account; reply, hide and delete it from Writ, showing Instagram each time. |

For `pages_messaging` and `instagram_manage_messages`, Meta also asks for
a cURL request from the API Integration Helper (App Dashboard, Messenger
or Instagram). It contains an access token: paste it only into Meta's
form.

## What to say for each permission

Meta wants a different text for each. Its prompts for `pages_messaging`,
`business_management` and `instagram_manage_comments` mention ads or
photo posts, which looks like a mistake on its page; answer for the
permission itself.

### pages_show_list

> Writ helps organisations answer the people who write to their Facebook
> Pages. When an owner or admin of a Writ workspace chooses Connect a
> Facebook Page, we use pages_show_list to get the Pages they manage and
> allowed, so those Pages can be connected to their workspace. We store
> the id and name of each connected Page and show them under Connected
> accounts. Without it, Writ could not know which Pages the person
> manages, and nothing could be connected.

### pages_manage_metadata

> When a Page is connected, Writ subscribes it to our webhook for
> messages, message echoes, standby and feed events, with the Page's own
> token. This is how a new message or comment reaches the organisation's
> inbox in Writ within moments. When the Page is disconnected in Writ, we
> remove the subscription. We do not change any other Page setting.
> Without it, staff would not see new messages in Writ at all.

### pages_messaging

> Staff read and answer their Page's Messenger conversations in Writ's
> shared inbox. A member of the public writes to the Page first; the
> message appears in Writ, where a team member can answer it, link the
> conversation to the person's record or mark it done. When a Page is
> first connected we also bring in up to its 100 most recent
> conversations, up to 20 messages each, so staff can see what was said
> before. Replies are sent as standard responses within 24 hours of the
> person's last message, and Writ refuses to send after that. The
> organisation can turn on an automatic acknowledgement or an
> out-of-hours message, at most one per conversation per day. Writ does
> not use Messenger for promotions or bulk messages. Without it, teams
> would have to answer outside Writ, with no shared record of who
> replied.

### pages_read_engagement

> Writ uses this permission to read the name and id of the Page a customer
> connects, so their team can see which Page a message, comment or post
> belongs to when several are connected. It is also required by
> pages_manage_posts, which is the main permission we use it with:
> customers write and schedule posts to their Page in Writ. We do not
> collect lists of followers or insights. Without it, customers could not
> publish to their Page from Writ.

### pages_manage_posts

> Teams write posts for their own Page in Writ, with text, a link or up to
> ten pictures, and choose when they go out. A post is published only
> after an owner or admin of the workspace approves it, and any change
> sends it back for approval. Writ then publishes it to the Page at the
> chosen time. Writ creates posts only: it does not edit or delete posts
> already on the Page, which the team does on Facebook, so our recording
> shows a post being created, approved and published. Without it, a team
> could not have posts reviewed and scheduled in the place where they
> answer the public.

### pages_read_user_content

> People often ask an organisation a question in a comment under a post
> rather than in a private message. Writ uses this permission to receive
> the comments people leave on the connected Page's posts, with the
> commenter's name, and shows them in the team's inbox next to private
> messages, so that none goes unanswered. If a comment is edited or
> removed on Facebook, Writ updates or removes its copy. We read comments
> only on Pages the customer connected. Without it, staff would have to
> check every post on Facebook by hand.

### pages_manage_engagement

> From a comment in Writ's inbox, a team member can publish a public reply
> as the Page, or hide an abusive comment and show it again. Only an owner
> or admin can delete a comment, after confirming. Each of these is a
> person's decision, about one comment at a time, and Writ records which
> team member did it. Nothing is hidden or deleted automatically. Without
> it, staff could see questions and abuse on their Page but not act on
> them.

### business_management

> Many organisations keep their Page in a business portfolio. We request
> business_management as a dependency, with pages_show_list as the main
> permission, so that Pages owned by a portfolio are listed when the
> person who manages them connects Writ. We do not read or change ad
> accounts, ads, billing or any other business asset. Without it, those
> organisations could not connect their Page.

### Business Asset User Profile Access (feature)

> When someone writes to a connected Page, Writ asks for that person's
> name and shows it on the conversation, so staff can greet them properly
> and tell one conversation from another. We request only the name: not
> the picture or any other profile field. It is not used for advertising
> or to build profiles. Without it, conversations would appear as
> "Someone on Facebook".

### instagram_basic

> When a customer connects a Page that has a linked Instagram professional
> account, Writ reads three fields of that account: its id, username and
> name. The name or username is shown under Connected accounts, and in
> the inbox and posts pages, so the team knows which account a message or
> post belongs to. Without it, Writ could not connect or identify the
> Instagram account.

### instagram_manage_messages

> Staff read and answer direct messages sent to their organisation's
> Instagram account in the same Writ inbox as their other messages. The
> person always writes first. A team member's reply is sent within 24
> hours of the person's last message, and Writ refuses to send later.
> Writ shows the sender's name or username, and does not send promotions
> or start conversations. Without it, organisations with one small team
> would have to watch a separate Instagram inbox.

### instagram_content_publish

> Teams prepare Instagram feed posts in Writ, with one to ten pictures, a
> caption and a description of each picture for people who cannot see it.
> For example, a community office can post its holiday hours. An owner or
> admin approves each post before Writ publishes it to the organisation's
> own Instagram account at the chosen time. Without it, Instagram posts
> could not go through the same approval and schedule as Facebook posts.

### instagram_manage_comments

> Comments people leave on the connected Instagram account's posts appear
> in the team's Writ inbox. From there a team member can reply in public
> or hide an abusive comment and show it again, and an owner or admin can
> delete one after confirming. Each action is taken by a person on one
> comment. Without it, questions asked under Instagram posts would be
> missed, and abuse could not be dealt with from the inbox.

## Data handling questions

Shown once the business is verified. They are statements by the company,
so the person submitting confirms each one.

| Question | Draft answer |
|---|---|
| Who else handles Meta's data for you? | Amazon Web Services: IT and cloud, in Canada (ca-central-1). **Confirm** no other service receives it when submitting: error reports carry no message text (decision 0040), and the AI assistants do not read the social inbox. |
| Which company is responsible, and where? | **Blank:** Writ's legal name; Canada. |
| Personal data given to public authorities for national security in the past 12 months? | **The company answers.** |
| Policies for requests from public authorities? | **The company answers.** Say only what is written down. |

## Submitting

1. Settle the gaps, then complete the checklist at the top.
2. App Review → Permissions and features: request advanced access for
   each permission in the submission. A grey button means Meta has not
   logged a successful call yet.
3. Paste each text and add its recording.
4. Paste the testing instructions and give the reviewer's credentials.
5. Answer the data handling questions and submit. Meta may ask the person
   submitting for government ID and a live selfie: that is theirs to do.
6. Do not change the app's settings during the review; it can restart it.
7. Approved: switch the app to **Live**, then connect a Page from a
   Facebook account with no role on the app. Refused: read the reason
   for each permission; the others can still be approved.

## Sources

Read 2026-12-23 at developers.facebook.com: Permissions reference;
Business Asset User Profile Access; App Review, its submission guide,
screen recordings and content pages; Business Verification; the data
handling questions preview; Platform Terms (updated 2026-02-03);
Developer Policies (updated 2026-12-01). Not read: Community Standards,
the App Review FAQ and "Common mistakes".

In Writ: decisions 0024, 0025, 0029, 0034, 0035, 0039 and 0041, and
runbooks/meta-facebook-test.md.
