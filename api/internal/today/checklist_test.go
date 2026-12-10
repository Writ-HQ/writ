package today

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// fakeSetup answers for every module the checklist asks, and records what
// was asked.
type fakeSetup struct {
	people, members, invitations, accounts int
	openForm, sentMailing                  bool
	err                                    error
	asked                                  []string
}

func (f *fakeSetup) ListPeople(_ context.Context, _ auth.User, _ tenants.Membership, _ contacts.Filter, _ string, limit int) ([]contacts.Person, string, error) {
	f.asked = append(f.asked, "people")
	return make([]contacts.Person, min(f.people, limit)), "", f.err
}

func (f *fakeSetup) ListMembers(_ context.Context, _ auth.User, _ tenants.Membership, _ string, limit int) ([]tenants.Member, string, error) {
	f.asked = append(f.asked, "members")
	return make([]tenants.Member, min(f.members, limit)), "", f.err
}

func (f *fakeSetup) ListInvitations(_ context.Context, _ auth.User, _ tenants.Membership, _ string, limit int) ([]tenants.Invitation, string, error) {
	f.asked = append(f.asked, "invitations")
	return make([]tenants.Invitation, min(f.invitations, limit)), "", f.err
}

func (f *fakeSetup) ListAccounts(_ context.Context, _ auth.User, _ tenants.Membership, _ string, limit int) ([]social.Account, string, error) {
	f.asked = append(f.asked, "accounts")
	return make([]social.Account, min(f.accounts, limit)), "", f.err
}

func (f *fakeSetup) HasOpenForm(context.Context, auth.User, tenants.Membership) (bool, error) {
	f.asked = append(f.asked, "forms")
	return f.openForm, f.err
}

func (f *fakeSetup) HasSentMailing(context.Context, auth.User, tenants.Membership) (bool, error) {
	f.asked = append(f.asked, "mailings")
	return f.sentMailing, f.err
}

func withSetup(f *fakeSetup) *Handler {
	return NewHandler(&fakeCases{}, &fakeTasks{}).WithSetup(Setup{People: f, Team: f, Social: f, Forms: f, Mailings: f})
}

func TestChecklist(t *testing.T) {
	ctx := context.Background()
	user := auth.User{ID: uuid.New()}
	owner := tenants.Membership{Role: tenants.RoleOwner}

	t.Run("a new workspace has everything to do, in order", func(t *testing.T) {
		f := &fakeSetup{members: 1}
		steps, err := withSetup(f).checklist(ctx, user, owner)
		if err != nil {
			t.Fatal(err)
		}
		want := []Step{{AddPeople, false}, {InviteTeam, false}, {ConnectSocial, false}, {OpenSignupForm, false}, {SendMailing, false}}
		if !slices.Equal(steps, want) {
			t.Errorf("steps = %+v, want %+v", steps, want)
		}
	})

	t.Run("items tick themselves off from what exists", func(t *testing.T) {
		f := &fakeSetup{people: 3, members: 1, invitations: 1, openForm: true}
		steps, err := withSetup(f).checklist(ctx, user, owner)
		if err != nil {
			t.Fatal(err)
		}
		want := []Step{{AddPeople, true}, {InviteTeam, true}, {ConnectSocial, false}, {OpenSignupForm, true}, {SendMailing, false}}
		if !slices.Equal(steps, want) {
			t.Errorf("steps = %+v, want %+v", steps, want)
		}
	})

	t.Run("a second member is enough for the team, without asking about invitations", func(t *testing.T) {
		f := &fakeSetup{members: 2}
		steps, err := withSetup(f).checklist(ctx, user, owner)
		if err != nil || !steps[1].Done || slices.Contains(f.asked, "invitations") {
			t.Errorf("steps = %+v, err %v, asked %v", steps, err, f.asked)
		}
	})

	t.Run("gone once everything is done", func(t *testing.T) {
		f := &fakeSetup{people: 1, members: 2, accounts: 1, openForm: true, sentMailing: true}
		steps, err := withSetup(f).checklist(ctx, user, owner)
		if err != nil || steps != nil {
			t.Errorf("steps = %+v, err %v", steps, err)
		}
	})

	t.Run("hidden: nothing shown and nothing asked", func(t *testing.T) {
		f := &fakeSetup{}
		hidden := tenants.Membership{Role: tenants.RoleOwner, Tenant: tenants.Tenant{ChecklistHidden: true}}
		steps, err := withSetup(f).checklist(ctx, user, hidden)
		if err != nil || steps != nil || len(f.asked) != 0 {
			t.Errorf("steps = %+v, err %v, asked %v", steps, err, f.asked)
		}
	})

	t.Run("only the items of the sections the workspace shows", func(t *testing.T) {
		f := &fakeSetup{members: 1}
		chose := tenants.Membership{Role: tenants.RoleOwner, Tenant: tenants.Tenant{Sections: []tenants.Section{tenants.SectionEmail, tenants.SectionPosts}}}
		steps, err := withSetup(f).checklist(ctx, user, chose)
		if err != nil {
			t.Fatal(err)
		}
		want := []Step{{AddPeople, false}, {InviteTeam, false}, {ConnectSocial, false}, {SendMailing, false}}
		if !slices.Equal(steps, want) || slices.Contains(f.asked, "forms") {
			t.Errorf("steps = %+v, want %+v; asked %v", steps, want, f.asked)
		}
		none := tenants.Membership{Role: tenants.RoleOwner, Tenant: tenants.Tenant{Sections: []tenants.Section{}}}
		steps, err = withSetup(&fakeSetup{members: 1}).checklist(ctx, user, none)
		if err != nil || !slices.Equal(steps, []Step{{AddPeople, false}, {InviteTeam, false}}) {
			t.Errorf("no sections: steps = %+v, err %v", steps, err)
		}
	})

	t.Run("off without setup", func(t *testing.T) {
		steps, err := NewHandler(&fakeCases{}, &fakeTasks{}).checklist(ctx, user, owner)
		if err != nil || steps != nil {
			t.Errorf("steps = %+v, err %v", steps, err)
		}
	})

	t.Run("each role gets only the items it may do", func(t *testing.T) {
		for _, role := range []tenants.Role{tenants.RoleOwner, tenants.RoleAdmin, tenants.RoleStaff, tenants.RoleVolunteer} {
			f := &fakeSetup{members: 1}
			h := withSetup(f)
			steps, err := h.checklist(ctx, user, tenants.Membership{Role: role})
			if err != nil {
				t.Fatal(err)
			}
			var want []Step
			for _, it := range h.items() {
				if role.Can(it.may) {
					want = append(want, Step{Item: it.item})
				}
			}
			if !slices.Equal(steps, want) {
				t.Errorf("%s: steps = %+v, want %+v", role, steps, want)
			}
			if len(want) == 0 && len(f.asked) != 0 {
				t.Errorf("%s may do nothing on the list, but %v were asked", role, f.asked)
			}
		}
	})

	t.Run("errors pass through", func(t *testing.T) {
		f := &fakeSetup{err: errors.New("down")}
		if _, err := withSetup(f).checklist(ctx, user, owner); err == nil {
			t.Error("an error was swallowed")
		}
	})
}

func TestItemsMatchTheContract(t *testing.T) {
	for _, it := range (&Handler{setup: &Setup{}}).items() {
		if !oapi.ChecklistItemKind(it.item).Valid() {
			t.Errorf("item %s is not in the contract", it.item)
		}
	}
}
