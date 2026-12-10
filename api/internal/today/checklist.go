package today

import (
	"context"
	"slices"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Item is one step of the getting-started checklist (decision 0053).
type Item string

// The items, in the order Today shows them: people first, since that is
// where Writ starts to be useful.
const (
	AddPeople      Item = "add_people"
	InviteTeam     Item = "invite_team"
	ConnectSocial  Item = "connect_social"
	OpenSignupForm Item = "open_signup_form"
	SendMailing    Item = "send_mailing"
)

// Step is an item and whether it is done.
type Step struct {
	Item Item
	Done bool
}

// Setup is what the checklist asks the modules that hold the work. Each
// item is worked out from what exists, so it ticks itself off; nothing
// about it is stored.
type Setup struct {
	People   People
	Team     Team
	Social   Social
	Forms    Forms
	Mailings Mailings
}

// People is what the checklist needs from the contacts module.
type People interface {
	ListPeople(ctx context.Context, user auth.User, m tenants.Membership, f contacts.Filter, cursor string, limit int) ([]contacts.Person, string, error)
}

// Team is what the checklist needs from the tenants module.
type Team interface {
	ListMembers(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]tenants.Member, string, error)
	ListInvitations(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]tenants.Invitation, string, error)
}

// Social is what the checklist needs from the social module.
type Social interface {
	ListAccounts(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]social.Account, string, error)
}

// Forms is what the checklist needs from the forms module.
type Forms interface {
	HasOpenForm(ctx context.Context, user auth.User, m tenants.Membership) (bool, error)
}

// Mailings is what the checklist needs from the messaging module.
type Mailings interface {
	HasSentMailing(ctx context.Context, user auth.User, m tenants.Membership) (bool, error)
}

// WithSetup turns the checklist on; without it Today has none.
func (h *Handler) WithSetup(s Setup) *Handler {
	h.setup = &s
	return h
}

// item is one item, who may do it, the sections it belongs to (none for
// those every workspace has), and how to tell it is done.
type item struct {
	item     Item
	may      tenants.Permission
	sections []tenants.Section
	done     func(ctx context.Context, user auth.User, m tenants.Membership) (bool, error)
}

// shown reports whether the tenant shows a section the item belongs to
// (decision 0066): a workspace that chose no social media is not asked to
// connect it.
func (it item) shown(t tenants.Tenant) bool {
	if len(it.sections) == 0 {
		return true
	}
	return slices.ContainsFunc(it.sections, t.Shows)
}

func (h *Handler) items() []item {
	s := h.setup
	return []item{
		{AddPeople, tenants.ImportManage, nil, func(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
			people, _, err := s.People.ListPeople(ctx, user, m, contacts.Filter{}, "", 1)
			return len(people) > 0, err
		}},
		{InviteTeam, tenants.MemberManage, nil, func(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
			members, _, err := s.Team.ListMembers(ctx, user, m, "", 2)
			if err != nil || len(members) > 1 {
				return len(members) > 1, err
			}
			pending, _, err := s.Team.ListInvitations(ctx, user, m, "", 1)
			return len(pending) > 0, err
		}},
		{ConnectSocial, tenants.SocialManage, []tenants.Section{tenants.SectionInbox, tenants.SectionPosts}, func(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
			accounts, _, err := s.Social.ListAccounts(ctx, user, m, "", 1)
			return len(accounts) > 0, err
		}},
		{OpenSignupForm, tenants.FormManage, []tenants.Section{tenants.SectionForms}, func(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
			return s.Forms.HasOpenForm(ctx, user, m)
		}},
		{SendMailing, tenants.MailingSend, []tenants.Section{tenants.SectionEmail}, func(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
			return s.Mailings.HasSentMailing(ctx, user, m)
		}},
	}
}

// checklist returns the caller's checklist: the items their role may do,
// in the sections the workspace shows, in order. It is nil when the checklist is off, when an owner or admin
// hid it, when the caller may do none of the items, or once every item is
// done. Nothing is asked of the modules when it is hidden or off.
func (h *Handler) checklist(ctx context.Context, user auth.User, m tenants.Membership) ([]Step, error) {
	if h.setup == nil || m.Tenant.ChecklistHidden {
		return nil, nil
	}
	var steps []Step
	left := false
	for _, it := range h.items() {
		if !m.Role.Can(it.may) || !it.shown(m.Tenant) {
			continue
		}
		done, err := it.done(ctx, user, m)
		if err != nil {
			return nil, err
		}
		steps = append(steps, Step{Item: it.item, Done: done})
		left = left || !done
	}
	if !left {
		return nil, nil
	}
	return steps, nil
}
