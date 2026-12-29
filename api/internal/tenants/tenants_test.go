package tenants

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The whole permission table, written out. Changing who may do what means
// changing this test, on purpose.
func TestAtMost(t *testing.T) {
	for _, c := range []struct{ r, limit, want Role }{
		{RoleOwner, RoleAdmin, RoleAdmin},
		{RoleAdmin, RoleOwner, RoleAdmin},
		{RoleStaff, RoleAdmin, RoleStaff},
		{RoleVolunteer, RoleStaff, RoleVolunteer},
		{RoleAdmin, RoleAdmin, RoleAdmin},
		{RoleAdmin, "boss", ""},
		{"", RoleStaff, ""},
	} {
		if got := c.r.AtMost(c.limit); got != c.want {
			t.Errorf("%q.AtMost(%q) = %q, want %q", c.r, c.limit, got, c.want)
		}
	}
}

func TestPermissionTable(t *testing.T) {
	want := map[Role]map[Permission]bool{
		RoleOwner: {TenantRead: true, TenantUpdate: true, MemberRead: true, MemberManage: true,
			PersonRead: true, PersonWrite: true, PersonDelete: true, ActivityManage: true, TagManage: true, FieldManage: true,
			CaseRead: true, CaseWrite: true, CaseDelete: true, TopicManage: true, ListRead: true, ListManage: true,
			ImportManage: true, ExportManage: true, MailingWrite: true, MailingSend: true, MailSettingsManage: true,
			FormRead: true, FormManage: true, InboxRead: true, InboxReply: true, SocialManage: true,
			PostWrite: true, PostApprove: true, AuditRead: true,
			PaymentRead: true, PaymentRequest: true, PaymentManage: true, APIKeyManage: true, WebhookManage: true, MailboxManageOwn: true,
			MembershipRead: true, MembershipWrite: true, MembershipManage: true,
			ShiftRead: true, ShiftWrite: true, ShiftManage: true,
			PetitionRead: true, PetitionWrite: true, PetitionManage: true, BillingManage: true,
			BreachReport: true, BreachManage: true,
			EventRead: true, EventWrite: true, EventManage: true, MapRead: true, AssistManage: true},
		RoleAdmin: {TenantRead: true, TenantUpdate: true, MemberRead: true, MemberManage: true,
			PersonRead: true, PersonWrite: true, PersonDelete: true, ActivityManage: true, TagManage: true, FieldManage: true,
			CaseRead: true, CaseWrite: true, CaseDelete: true, TopicManage: true, ListRead: true, ListManage: true,
			ImportManage: true, ExportManage: true, MailingWrite: true, MailingSend: true, MailSettingsManage: true,
			FormRead: true, FormManage: true, InboxRead: true, InboxReply: true, SocialManage: true,
			PostWrite: true, PostApprove: true, AuditRead: false,
			PaymentRead: true, PaymentRequest: true, PaymentManage: false, APIKeyManage: true, WebhookManage: true, MailboxManageOwn: true,
			MembershipRead: true, MembershipWrite: true, MembershipManage: true,
			ShiftRead: true, ShiftWrite: true, ShiftManage: true,
			PetitionRead: true, PetitionWrite: true, PetitionManage: true, BillingManage: false,
			BreachReport: true, BreachManage: false,
			EventRead: true, EventWrite: true, EventManage: true, MapRead: true, AssistManage: true},
		RoleStaff: {TenantRead: true, TenantUpdate: false, MemberRead: true, MemberManage: false,
			PersonRead: true, PersonWrite: true, PersonDelete: true, ActivityManage: false, TagManage: false, FieldManage: false,
			CaseRead: true, CaseWrite: true, CaseDelete: false, TopicManage: false, ListRead: true, ListManage: true,
			ImportManage: false, ExportManage: false, MailingWrite: true, MailingSend: false, MailSettingsManage: false,
			FormRead: true, FormManage: false, InboxRead: true, InboxReply: true, SocialManage: false,
			PostWrite: true, PostApprove: false, AuditRead: false,
			PaymentRead: true, PaymentRequest: true, PaymentManage: false, APIKeyManage: false, WebhookManage: false, MailboxManageOwn: true,
			MembershipRead: true, MembershipWrite: true, MembershipManage: false,
			ShiftRead: true, ShiftWrite: true, ShiftManage: false,
			PetitionRead: true, PetitionWrite: true, PetitionManage: false, BillingManage: false,
			BreachReport: true, BreachManage: false,
			EventRead: true, EventWrite: true, EventManage: false, MapRead: true},
		RoleVolunteer: {TenantRead: true, TenantUpdate: false, MemberRead: false, MemberManage: false,
			PersonRead: false, PersonWrite: false, PersonDelete: false, ActivityManage: false, TagManage: false, FieldManage: false,
			CaseRead: false, CaseWrite: false, CaseDelete: false, TopicManage: false, ListRead: true, ListManage: false,
			ImportManage: false, ExportManage: false, MailingWrite: false, MailingSend: false, MailSettingsManage: false,
			FormRead: false, FormManage: false, InboxRead: false, InboxReply: false, SocialManage: false,
			PostWrite: false, PostApprove: false, AuditRead: false,
			PaymentRead: false, PaymentRequest: false, PaymentManage: false, APIKeyManage: false, WebhookManage: false, MailboxManageOwn: false,
			MembershipRead: false, MembershipWrite: false, MembershipManage: false,
			ShiftRead: false, ShiftWrite: false, ShiftManage: false,
			PetitionRead: false, PetitionWrite: false, PetitionManage: false, BillingManage: false,
			BreachReport: true, BreachManage: false,
			EventRead: false, EventWrite: false, EventManage: false, MapRead: false},
	}
	if len(rolePermissions) != len(want) {
		t.Errorf("the table has %d roles, want %d", len(rolePermissions), len(want))
	}
	for role, permissions := range want {
		for permission, allowed := range permissions {
			if got := role.Can(permission); got != allowed {
				t.Errorf("%s.Can(%s) = %v, want %v", role, permission, got, allowed)
			}
		}
	}
	// Nothing is granted that is not written out above.
	for role, granted := range rolePermissions {
		for _, permission := range granted {
			if !want[role][permission] {
				t.Errorf("%s holds %s, which this test does not grant", role, permission)
			}
		}
	}

	// Anything unknown is denied.
	if Role("superuser").Can(TenantRead) || Role("").Can(TenantRead) {
		t.Error("an unknown role was granted a permission")
	}
	if RoleOwner.Can("tenant.delete") {
		t.Error("an unknown permission was granted")
	}
}

// The pattern the database enforces on tenants.slug.
var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func TestSlugBase(t *testing.T) {
	tests := map[string]string{
		"Example Campaign":           "example-campaign",
		"Comité de Montréal":         "comite-de-montreal",
		"Association de Québec—Est":  "association-de-quebec-est",
		"  Riding   Association  ":   "riding-association",
		"Ward 7 / District 12":       "ward-7-district-12",
		"L'Assomption":               "l-assomption",
		"---":                        "tenant",
		"":                           "tenant",
		"日本語":                        "tenant",
		"Example (2026) Campaign!!!": "example-2026-campaign",
		strings.Repeat("a", 300):     strings.Repeat("a", slugBaseMax),
		strings.Repeat("ab ", 100):   strings.TrimSuffix(strings.Repeat("ab-", 18), "-"),
		"UPPER lower MiXeD":          "upper-lower-mixed",
		"trailing hyphen at the cut " + strings.Repeat("x", 27) + " yy": "trailing-hyphen-at-the-cut-" + strings.Repeat("x", 27),
	}
	for name, want := range tests {
		got := slugBase(name)
		if got != want {
			t.Errorf("slugBase(%q) = %q, want %q", name, got, want)
		}
		if len(got) > slugBaseMax || !slugPattern.MatchString(got) {
			t.Errorf("slugBase(%q) = %q is not a valid slug base", name, got)
		}
	}
}

func TestNewSlugIsValidAndDifferentEveryTime(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range []string{"Example Campaign", "", strings.Repeat("long name ", 40), "Comité de Montréal"} {
		for range 200 {
			slug := newSlug(name)
			if !slugPattern.MatchString(slug) || len(slug) > slugMaxLen {
				t.Fatalf("newSlug(%q) = %q does not fit the database constraint", name, slug)
			}
			if !strings.HasPrefix(slug, slugBase(name)+"-") {
				t.Fatalf("newSlug(%q) = %q does not start with the name", name, slug)
			}
			if seen[slug] {
				t.Fatalf("newSlug(%q) repeated %q", name, slug)
			}
			seen[slug] = true
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	got, err := decodeCursor(encodeCursor(id))
	if err != nil || got != id {
		t.Errorf("decodeCursor(encodeCursor(%s)) = %s, %v", id, got, err)
	}
	if got, err := decodeCursor(""); err != nil || got != uuid.Nil {
		t.Errorf("the empty cursor = %s, %v; want the zero UUID", got, err)
	}
	for _, bad := range []string{"not base64!", "c2hvcnQ", id.String(), encodeCursor(uuid.Nil), strings.Repeat("A", 200)} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeCursor(%q) error = %v, want ErrInvalidCursor", bad, err)
		}
	}
}

func TestCanCreate(t *testing.T) {
	member, admin := auth.User{ID: uuid.New()}, auth.User{ID: uuid.New(), PlatformAdmin: true}

	restricted := NewService(nil, Options{})
	can := func(s *Service, user auth.User) bool {
		t.Helper()
		may, err := s.CanCreate(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		return may
	}
	if can(restricted, member) || !can(restricted, admin) {
		t.Error("without self-service, only a platform admin may create a tenant")
	}
	open := NewService(nil, Options{SelfServe: true})
	if !can(open, member) || !can(open, admin) {
		t.Error("with self-service, anyone signed in may create a tenant")
	}
}

func TestValidation(t *testing.T) {
	var invalid *InvalidError

	for _, name := range []string{"", "   ", "\t\n"} {
		if _, err := validName(name); !errors.As(err, &invalid) || !invalid.Required || invalid.Field != "name" {
			t.Errorf("validName(%q) error = %v, want name required", name, err)
		}
	}
	if _, err := validName(strings.Repeat("é", 201)); !errors.As(err, &invalid) || invalid.Required {
		t.Errorf("a 201-character name: error = %v, want invalid", err)
	}
	// Characters, not bytes: 200 accented letters are 400 bytes.
	if got, err := validName("  " + strings.Repeat("é", 200) + "  "); err != nil || got != strings.Repeat("é", 200) {
		t.Errorf("a 200-character name was rejected or not trimmed: %v", err)
	}
	if _, err := validName("bad \xff bytes"); !errors.As(err, &invalid) {
		t.Errorf("invalid UTF-8: error = %v, want invalid", err)
	}

	for _, locale := range []string{"en", "fr"} {
		if err := validLocale(locale); err != nil {
			t.Errorf("validLocale(%q) = %v", locale, err)
		}
	}
	for _, locale := range []string{"", "EN", "fr-CA", "de"} {
		if err := validLocale(locale); !errors.As(err, &invalid) || invalid.Field != "default_locale" {
			t.Errorf("validLocale(%q) error = %v, want default_locale invalid", locale, err)
		}
	}
}

func TestOnlyASlugCollisionIsRetried(t *testing.T) {
	collision := &pgconn.PgError{Code: "23505", ConstraintName: "tenants_slug_key"}
	if !isSlugCollision(collision) || !isSlugCollision(errors.Join(errors.New("wrapped"), collision)) {
		t.Error("a slug collision was not recognised")
	}
	for name, err := range map[string]error{
		"another unique constraint": &pgconn.PgError{Code: "23505", ConstraintName: "memberships_tenant_id_user_id_key"},
		"a check violation":         &pgconn.PgError{Code: "23514", ConstraintName: "tenants_slug_key"},
		"not a database error":      errors.New("boom"),
		"nil":                       nil,
	} {
		if isSlugCollision(err) {
			t.Errorf("%s was treated as a slug collision", name)
		}
	}
}

func TestRolesMatchTheDatabaseAndTheContract(t *testing.T) {
	// memberships.role CHECK (role IN ('owner', 'admin', 'staff', 'volunteer'))
	want := []string{"admin", "owner", "staff", "volunteer"}
	var got []string
	for role := range rolePermissions {
		got = append(got, string(role))
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("roles = %v, want %v", got, want)
	}
}

func TestKindsMatchTheDatabaseAndTheContract(t *testing.T) {
	// tenants.kind CHECK (kind IN ('office', 'campaign', 'advocacy', 'charity', 'business'))
	want := []string{"advocacy", "business", "campaign", "charity", "office"}
	got := make([]string, len(Kinds))
	for i, kind := range Kinds {
		got[i] = string(kind)
		if !oapi.TenantKind(kind).Valid() {
			t.Errorf("kind %q is not in the TenantKind enum of the contract", kind)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}
}

func TestKindValidation(t *testing.T) {
	var invalid *InvalidError
	for _, kind := range Kinds {
		if err := validKind(kind); err != nil {
			t.Errorf("validKind(%q) = %v", kind, err)
		}
	}
	if err := validKind(""); !errors.As(err, &invalid) || !invalid.Required || invalid.Field != "kind" {
		t.Errorf("validKind(\"\") error = %v, want kind required", err)
	}
	for _, kind := range []Kind{"party", "Office", " office", "constituency"} {
		if err := validKind(kind); !errors.As(err, &invalid) || invalid.Required || invalid.Field != "kind" {
			t.Errorf("validKind(%q) error = %v, want kind invalid", kind, err)
		}
	}
}

func TestRoleValidation(t *testing.T) {
	var invalid *InvalidError
	for role := range rolePermissions {
		if err := validRole(role); err != nil {
			t.Errorf("validRole(%q) = %v", role, err)
		}
	}
	if err := validRole(""); !errors.As(err, &invalid) || !invalid.Required || invalid.Field != "role" {
		t.Errorf("validRole(\"\") error = %v, want role required", err)
	}
	for _, role := range []Role{"superuser", "Owner", "member", " admin"} {
		if err := validRole(role); !errors.As(err, &invalid) || invalid.Required || invalid.Field != "role" {
			t.Errorf("validRole(%q) error = %v, want role invalid", role, err)
		}
	}
}

func TestPageParams(t *testing.T) {
	limit := func(n int32) *oapi.Limit { return &n }
	cursor := "abc"
	tests := []struct {
		name     string
		cursor   *oapi.Cursor
		limit    *oapi.Limit
		wantSize int
		wantOK   bool
	}{
		{"nothing given means the default", nil, nil, 0, true},
		{"a limit in range", &cursor, limit(10), 10, true},
		{"the largest limit", nil, limit(MaxPageSize), MaxPageSize, true},
		{"zero is out of range", nil, limit(0), 0, false},
		{"negative is out of range", nil, limit(-1), 0, false},
		{"too large", nil, limit(MaxPageSize + 1), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			after, size, ok := pageParams(tt.cursor, tt.limit)
			if size != tt.wantSize || ok != tt.wantOK {
				t.Errorf("size, ok = %d, %v, want %d, %v", size, ok, tt.wantSize, tt.wantOK)
			}
			if ok && tt.cursor != nil && after != *tt.cursor {
				t.Errorf("cursor = %q, want %q", after, *tt.cursor)
			}
		})
	}
}

func TestEmailValidation(t *testing.T) {
	var invalid *InvalidError
	for in, want := range map[string]string{
		"sam.example@example.test":     "sam.example@example.test",
		"  Sam.Example@Example.test  ": "Sam.Example@Example.test",
		"a@b":                          "a@b",
		"élise@exemple.test":           "élise@exemple.test",
	} {
		if got, err := validEmail(in); err != nil || got != want {
			t.Errorf("validEmail(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := validEmail("   "); !errors.As(err, &invalid) || !invalid.Required || invalid.Field != "email" {
		t.Errorf("a blank address: error = %v, want email required", err)
	}
	for _, in := range []string{
		"no-at-sign", "@example.test", "sam@", "sam@two@example.test", "sam example@example.test",
		"sam@exam\nple.test", "sam\x00@example.test", strings.Repeat("a", 310) + "@example.test", "bad \xff@example.test",
	} {
		if _, err := validEmail(in); !errors.As(err, &invalid) || invalid.Required || invalid.Field != "email" {
			t.Errorf("validEmail(%q) error = %v, want email invalid", in, err)
		}
	}
}

func TestInvitationTokens(t *testing.T) {
	token, hash := newInvitationToken()
	if len(token) != 43 || len(hash) != 32 {
		t.Fatalf("token of %d characters and hash of %d bytes, want 43 and 32", len(token), len(hash))
	}
	if again, ok := hashInvitationToken(token); !ok || !slices.Equal(again, hash) {
		t.Error("the token does not hash to what was stored")
	}
	if other, _ := newInvitationToken(); other == token {
		t.Error("two tokens are the same")
	}
	// What a caller might send that this service never issued.
	for _, bad := range []string{"", "abc", token[:42], token + "A", strings.Repeat("A", 42), "not base64 at all!"} {
		if _, ok := hashInvitationToken(bad); ok {
			t.Errorf("hashInvitationToken(%q) accepted it", bad)
		}
	}
}
