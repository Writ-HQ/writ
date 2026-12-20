package tenants

// Role is a member's role in one tenant. The values match the CHECK
// constraint on memberships.role and the Role enum in the API contract.
type Role string

// The four roles, from most to least access.
const (
	RoleOwner     Role = "owner"
	RoleAdmin     Role = "admin"
	RoleStaff     Role = "staff"
	RoleVolunteer Role = "volunteer"
)

// Permission is one thing a member may be allowed to do in a tenant,
// named "resource.action".
type Permission string

// Permissions. Add new ones here and grant them in rolePermissions; a
// permission no role holds is granted to nobody.
const (
	// TenantRead: see the tenant's own details.
	TenantRead Permission = "tenant.read"
	// TenantUpdate: change the tenant's name and default language.
	TenantUpdate Permission = "tenant.update"
	// MemberRead: see the team, with each member's name, email address
	// and role.
	MemberRead Permission = "member.read"
	// MemberManage: invite people, change members' roles and remove
	// members. Admins holding it still cannot act on owners, or on
	// invitations to be an owner, or make anyone an owner (members.go,
	// invitations.go). Leaving needs no permission.
	MemberManage Permission = "member.manage"
	// PersonRead: see the tenant's people, their households and the
	// tenant's tags.
	PersonRead Permission = "person.read"
	// PersonWrite: add people, change their details and where they live,
	// tag them, and make new tags.
	PersonWrite Permission = "person.write"
	// PersonDelete: delete a person, and undo that. Nothing is erased.
	PersonDelete Permission = "person.delete"
	// ActivityManage: change or delete any activity on a person's record.
	// Logging one is PersonWrite, and whoever logged an activity may change
	// or delete it with PersonWrite alone (decision 0054).
	ActivityManage Permission = "activity.manage"
	// TagManage: rename or delete a tag, which changes it for everyone
	// who has it.
	TagManage Permission = "tag.manage"
	// FieldManage: add, change and delete the custom fields people have.
	// Setting a person's values is PersonWrite.
	FieldManage Permission = "field.manage"
	// CaseRead: see the tenant's cases, their notes and history, and the
	// case topics.
	CaseRead Permission = "case.read"
	// CaseWrite: open cases, change them, add notes, and make topics.
	CaseWrite Permission = "case.write"
	// CaseDelete: delete a case, and undo that. Nothing is erased.
	CaseDelete Permission = "case.delete"
	// TopicManage: rename or delete a case topic, which changes it for
	// every case filed under it.
	TopicManage Permission = "topic.manage"
	// ListRead: see lists and the people in them. A role without
	// ListManage sees only the lists assigned to the member.
	ListRead Permission = "list.read"
	// ListManage: make, change and delete lists, and assign them.
	ListManage Permission = "list.manage"
	// ImportManage: bring people in from a spreadsheet, and undo an
	// import. Bulk changes to the tenant's data are for owners and admins.
	ImportManage Permission = "import.manage"
	// ExportManage: download people as a spreadsheet. Only owners and
	// admins may take data out of Writ (CLAUDE.md).
	ExportManage Permission = "export.manage"
	// MailingWrite: see mailings and the tenant's mail settings, write and
	// change drafts, and send a test to oneself.
	MailingWrite Permission = "mailing.write"
	// MailingSend: send a mailing to its audience, and stop one being
	// sent. Writing to many people at once is for owners and admins.
	MailingSend Permission = "mailing.send"
	// MailSettingsManage: set who the tenant's email is from, where
	// replies go, and the postal address every message carries.
	MailSettingsManage Permission = "mail_settings.manage"
	// FormRead: see the tenant's signup forms and how many people have
	// asked through each.
	FormRead Permission = "form.read"
	// FormManage: make, change, close and delete signup forms: public
	// pages, under the tenant's name, that add people who confirm.
	FormManage Permission = "form.manage"
	// InboxRead: see the tenant's Facebook Pages and Instagram accounts
	// and the conversations in its social inbox.
	InboxRead Permission = "inbox.read"
	// InboxReply: reply to conversations, and mark them done, read or
	// linked to a person.
	InboxReply Permission = "inbox.reply"
	// SocialManage: connect and disconnect Pages and accounts, and delete
	// conversations.
	SocialManage Permission = "social.manage"
	// PostWrite: see the tenant's posts, and write, change, delete and
	// submit them for approval.
	PostWrite Permission = "post.write"
	// PostApprove: approve posts to be published, or send them back.
	PostApprove Permission = "post.approve"
	// AuditRead: read the workspace's audit log, who did what and when
	// (decision 0043). Owners only: it shows what admins did too.
	AuditRead Permission = "audit.read"
	// APIKeyManage: make and revoke the workspace's API keys, which other
	// tools use to call the API as the member who made them (decision
	// 0056).
	APIKeyManage Permission = "api_key.manage"
	// WebhookManage: add, change and remove the workspace's webhook
	// endpoints, which send what happens to other tools (decision 0059).
	WebhookManage Permission = "webhook.manage"
	// MailboxManageOwn: connect, test and disconnect one's own mailbox,
	// which one's invitations are sent from (decision 0086). Each person
	// for themselves only: nobody manages or sends from another's.
	MailboxManageOwn Permission = "mailbox.manage_own"
	// PaymentRead: see whether the workspace's Helcim account is
	// connected, and its payments (decisions 0057 and 0088).
	PaymentRead Permission = "payment.read"
	// PaymentRequest: make a payment link, for an amount once or every
	// month, and stop monthly payments (decision 0089).
	PaymentRequest Permission = "payment.request"
	// PaymentManage: connect and disconnect the Helcim account the
	// workspace's money goes to. Owners only, as billing is.
	PaymentManage Permission = "payment.manage"
	// MembershipRead: see the workspace's membership types and its
	// people's memberships (decision 0062).
	MembershipRead Permission = "membership.read"
	// MembershipWrite: make people members, record renewals, cancel, and
	// ask for a membership's payment.
	MembershipWrite Permission = "membership.write"
	// MembershipManage: add and change membership types, and delete a
	// membership recorded by mistake.
	MembershipManage Permission = "membership.manage"
	// ShiftRead: see volunteer shifts, who is on them, volunteers' skills
	// and availability, and their hours (decision 0063).
	ShiftRead Permission = "shift.read"
	// ShiftWrite: add and change shifts, sign people up and mark them,
	// and record volunteers' skills, availability and hours.
	ShiftWrite Permission = "shift.write"
	// ShiftManage: the workspace's list of skills, and deleting shifts.
	ShiftManage Permission = "shift.manage"
	// PetitionRead: see petitions and who signed them (decision 0068).
	PetitionRead Permission = "petition.read"
	// PetitionWrite: write petitions and change them.
	PetitionWrite Permission = "petition.write"
	// PetitionManage: open, close and delete petitions, remove
	// signatures, and make a signature sheet, which is an export.
	PetitionManage Permission = "petition.manage"
	// BillingManage: subscribe the workspace to Writ, and manage the
	// subscription on Writ's billing page (decisions 0065 and 0087).
	// Owners only.
	BillingManage Permission = "billing.manage"
	// EventRead: see events and who answered them (decision 0071).
	EventRead Permission = "event.read"
	// EventWrite: add, change and cancel events, add people to them and
	// check them in.
	EventWrite Permission = "event.write"
	// EventManage: delete events.
	EventManage Permission = "event.manage"
	// MapRead: see where people and open cases are on the map (decision
	// 0075). The roles that see people.
	MapRead Permission = "map.read"
	// BreachReport: report a possible breach of personal information, which
	// tells the owners (decision 0070). Anyone on the team may, as anyone
	// may notice one.
	BreachReport Permission = "breach.report"
	// BreachManage: see and work the workspace's breach records, and print
	// its register. Owners only, as the activity log is: a breach is often
	// someone on the team's mistake, and working it reads who exported what.
	BreachManage Permission = "breach.manage"
	// AssistManage: turn the workspace's AI assistants on and off
	// (decision 0094). Each assistant's work is seen and decided with the
	// permissions of what it works on.
	AssistManage Permission = "assist.manage"
)

// rolePermissions is the whole permission table: what each role may do.
// It is deliberately explicit, one list per role with no inheritance, so
// that reading a role's line tells you everything it can do. A test pins
// the table; changing who can do what means changing that test too.
var rolePermissions = map[Role][]Permission{
	RoleOwner: {TenantRead, TenantUpdate, MemberRead, MemberManage,
		PersonRead, PersonWrite, PersonDelete, ActivityManage, TagManage, FieldManage,
		CaseRead, CaseWrite, CaseDelete, TopicManage, ListRead, ListManage, ImportManage, ExportManage,
		MailingWrite, MailingSend, MailSettingsManage, FormRead, FormManage,
		InboxRead, InboxReply, SocialManage, PostWrite, PostApprove, AuditRead,
		PaymentRead, PaymentRequest, PaymentManage, APIKeyManage, WebhookManage, MailboxManageOwn,
		MembershipRead, MembershipWrite, MembershipManage, ShiftRead, ShiftWrite, ShiftManage,
		PetitionRead, PetitionWrite, PetitionManage, BillingManage, BreachReport, BreachManage,
		EventRead, EventWrite, EventManage, MapRead, AssistManage},
	RoleAdmin: {TenantRead, TenantUpdate, MemberRead, MemberManage,
		PersonRead, PersonWrite, PersonDelete, ActivityManage, TagManage, FieldManage,
		CaseRead, CaseWrite, CaseDelete, TopicManage, ListRead, ListManage, ImportManage, ExportManage,
		MailingWrite, MailingSend, MailSettingsManage, FormRead, FormManage,
		InboxRead, InboxReply, SocialManage, PostWrite, PostApprove,
		PaymentRead, PaymentRequest, APIKeyManage, WebhookManage, MailboxManageOwn,
		MembershipRead, MembershipWrite, MembershipManage, ShiftRead, ShiftWrite, ShiftManage,
		PetitionRead, PetitionWrite, PetitionManage, BreachReport,
		EventRead, EventWrite, EventManage, MapRead, AssistManage},
	RoleStaff: {TenantRead, MemberRead,
		PersonRead, PersonWrite, PersonDelete,
		CaseRead, CaseWrite, ListRead, ListManage, MailingWrite, FormRead,
		InboxRead, InboxReply, PostWrite, PaymentRead, PaymentRequest, MembershipRead, MembershipWrite,
		ShiftRead, ShiftWrite, PetitionRead, PetitionWrite, BreachReport,
		EventRead, EventWrite, MapRead, MailboxManageOwn},
	// Volunteers see the people in the lists they are assigned, and no
	// one else.
	RoleVolunteer: {TenantRead, ListRead, BreachReport},
}

// rank orders the roles, most access first.
var rank = map[Role]int{RoleOwner: 0, RoleAdmin: 1, RoleStaff: 2, RoleVolunteer: 3}

// AtMost returns the lower of the two roles: r, or limit when limit gives
// less access. An unknown role on either side gives no role at all.
func (r Role) AtMost(limit Role) Role {
	a, okA := rank[r]
	b, okB := rank[limit]
	if !okA || !okB {
		return ""
	}
	if b > a {
		return limit
	}
	return r
}

// Can reports whether the role holds the permission. An unknown role
// holds none.
func (r Role) Can(p Permission) bool {
	for _, granted := range rolePermissions[r] {
		if granted == p {
			return true
		}
	}
	return false
}
