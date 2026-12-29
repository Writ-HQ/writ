// Package tenants owns tenants and memberships: who the customers are and
// which users belong to each, in what role.
//
// It is also where a request's tenant is established. Resolve is the one
// membership check: a tenant-scoped request reaches a handler only after
// Resolve has confirmed that the caller is an active member, and handlers
// then work inside database.WithTenant, where row-level security confines
// them to that tenant.
package tenants

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	// The time zone database, compiled in: the API's image has none of its
	// own, and Location needs every zone in TimeZones in every binary that
	// uses this package (server, worker, tests).
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

var (
	// ErrNotFound means the tenant does not exist as far as this caller
	// is concerned: it is missing, deleted, or the caller is not an
	// active member. The cases are deliberately indistinguishable.
	ErrNotFound = errors.New("tenants: not found")
	// ErrForbidden means the caller may not do this. For an action inside
	// a tenant it is returned only to members of that tenant; everyone
	// else gets ErrNotFound.
	ErrForbidden = errors.New("tenants: not allowed")
	// ErrInvalidCursor means the pagination cursor was not one this
	// service issued.
	ErrInvalidCursor = errors.New("tenants: invalid cursor")
	// ErrWorkspaceLimit means the caller has created as many workspaces as
	// a person may in a day (MaxCreationsPerDay, decision 0067).
	ErrWorkspaceLimit = errors.New("tenants: too many workspaces created today")
	// ErrEmailNotVerified means someone who is not a platform
	// administrator has no verified email address, which creating a
	// workspace through self-service needs (decision 0067): trial notices
	// and review decisions are emailed to the owner.
	ErrEmailNotVerified = errors.New("tenants: no verified email address")
)

// Self-service limits (decision 0067). Platform administrators, who set
// workspaces up for others, have neither.
const (
	// MaxCreationsPerDay is how many workspaces one person may create in
	// any 24 hours.
	MaxCreationsPerDay = 3
	// CreationWindow is the period MaxCreationsPerDay counts over.
	CreationWindow = 24 * time.Hour
)

// InvalidError reports input that failed validation. Field is the name of
// the request field; Required distinguishes a missing value from a bad one.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "tenants: " + e.Message }

// Tenant is a tenant as seen by one of its members.
type Tenant struct {
	ID            uuid.UUID
	Name          string
	Slug          string
	Kind          Kind
	DefaultLocale string
	// TimeZone is the tenant's clock, one of TimeZones.
	TimeZone string
	// ChecklistHidden is whether an owner or admin hid the getting-started
	// checklist on Today, for everyone (decision 0053).
	ChecklistHidden bool
	// Billing is whether the tenant is comped or on a trial (decision
	// 0064).
	Billing Billing
	// Sections are the sidebar sections it chose; nil is every section
	// (decision 0066, Shows).
	Sections []Section
	// Province is the two-letter code of its province or territory, and
	// GovernmentLevel an office's or campaign's level of government:
	// details the owner gave, empty if not.
	Province        string
	GovernmentLevel string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// DefaultTimeZone is a tenant's clock until an owner or admin changes it.
const DefaultTimeZone = "America/Toronto"

// TimeZones are the zones a tenant may choose: Canada's, as IANA names,
// with the three places that keep standard time all year (Atikokan,
// Blanc-Sablon, Creston). The database refuses any other (migrations
// 00030 and 00032), and a test fails if the contract, the database or the
// web app lists different ones.
var TimeZones = []string{
	"America/St_Johns", "America/Halifax", "America/Blanc-Sablon", "America/Toronto",
	"America/Atikokan", "America/Winnipeg", "America/Regina", "America/Edmonton",
	"America/Creston", "America/Vancouver", "America/Whitehorse",
}

// locations are TimeZones, loaded when the program starts. The time zone
// database is compiled in (time/tzdata, imported above), so every binary
// that uses this package has every zone, whatever the machine has. A zone
// that does not load is a mistake in TimeZones: the program stops at start
// rather than run on the wrong clock.
var locations = loadLocations(TimeZones)

func loadLocations(zones []string) map[string]*time.Location {
	out := make(map[string]*time.Location, len(zones))
	for _, zone := range zones {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			panic(fmt.Sprintf("tenants: time zone %q does not load: %v", zone, err))
		}
		out[zone] = loc
	}
	return out
}

// Location is the tenant's time zone; DefaultTimeZone for a tenant with
// none (a zero Tenant). A zone not in TimeZones, which the database does
// not allow, also gives DefaultTimeZone, and is logged with the tenant's
// id: nothing personal.
func (t Tenant) Location() *time.Location {
	if t.TimeZone == "" {
		return locations[DefaultTimeZone]
	}
	if loc, ok := locations[t.TimeZone]; ok {
		return loc
	}
	slog.Error("tenant time zone not allowed; using the default",
		"tenant_id", t.ID.String(), "time_zone", t.TimeZone, "default", DefaultTimeZone)
	return locations[DefaultTimeZone]
}

// Today is the date on the tenant's clock at now, as midnight UTC: the
// form dates (due dates, days of consent) are kept in.
func (t Tenant) Today(now time.Time) time.Time {
	y, m, d := now.In(t.Location()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Membership is the caller's standing in one tenant: the result of the
// membership check for a request.
type Membership struct {
	Tenant Tenant
	// MemberID is the id of the caller's own membership: the Member.ID
	// they appear under in the team list.
	MemberID uuid.UUID
	Role     Role
}

type membershipKey struct{}

// ContextWithMembership returns ctx carrying the request's tenant and the
// caller's role in it.
func ContextWithMembership(ctx context.Context, m Membership) context.Context {
	return context.WithValue(ctx, membershipKey{}, m)
}

// MembershipFromContext returns the tenant the request acts in and the
// caller's role. ok is false on a request that is not tenant-scoped.
func MembershipFromContext(ctx context.Context) (m Membership, ok bool) {
	m, ok = ctx.Value(membershipKey{}).(Membership)
	return m, ok
}

// DB is what the service needs from the database. *pgxpool.Pool
// implements it. Every query goes through database.WithUser or
// database.WithTenant; the service never queries outside them.
type DB interface {
	database.Beginner
}

// Options configures a Service.
type Options struct {
	// SelfServe lets any signed-in user create a tenant. When false, only
	// platform administrators may.
	SelfServe bool
	// Trials starts every new tenant but a campaign on the free trial
	// (decision 0064); without it, new tenants are comped.
	Trials bool
	// NewSlug generates a slug from a tenant's name. Tests replace it to
	// force collisions; leave it nil otherwise.
	NewSlug func(name string) string
	// EmailInvitations means this server sends email (MAIL_FROM is set):
	// invitations are emailed by a job, through Inserter, unless the
	// inviter asks for a link instead.
	EmailInvitations bool
	// Inserter enqueues the invitation email in the invitation's own
	// transaction. Required when EmailInvitations is true.
	Inserter jobs.Inserter
}

// Service implements the tenants module.
type Service struct {
	db   DB
	opts Options
	// removedHooks run when a member leaves or is removed.
	removedHooks []MemberRemovedHook
	// setup applies a new tenant's starter set; nil takes no Setup.
	setup SetupApplier
}

// MemberRemovedHook runs inside the transaction that takes a member off
// the team (leaving or removed), with the tenant set, after the
// membership is gone. Other modules use it to drop what the member held
// in the tenant (list assignments). Hooks are set when the server is
// wired, so this module never imports theirs.
type MemberRemovedHook func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error

// OnMemberRemoved adds a hook that every removal runs.
func (s *Service) OnMemberRemoved(hook MemberRemovedHook) {
	s.removedHooks = append(s.removedHooks, hook)
}

// NewService returns a Service. db is the application pool.
func NewService(db DB, opts Options) *Service {
	if opts.NewSlug == nil {
		opts.NewSlug = newSlug
	}
	return &Service{db: db, opts: opts}
}

const (
	maxNameRunes = 200
	// DefaultPageSize is how many tenants a list returns when the caller
	// does not say.
	DefaultPageSize = 25
	// MaxPageSize is the most a caller may ask for.
	MaxPageSize = 100
	// How many slugs to try before giving up. One is nearly always enough.
	slugAttempts = 5
	// PostgreSQL's code for a unique constraint violation.
	uniqueViolation = "23505"
	slugConstraint  = "tenants_slug_key"
)

// CanCreate reports whether the user may create a tenant at all, before
// the day's limit (MayCreateNow) and the kinds they may choose.
//
// Someone who may only because they were invited to Writ (decision 0105)
// may until that invitation has made a workspace.
func (s *Service) CanCreate(ctx context.Context, user auth.User) (bool, error) {
	if s.opts.SelfServe || user.PlatformAdmin {
		return true, nil
	}
	return s.hasInvitationToWrit(ctx, user)
}

// CreatableKinds are the kinds the user may create, in Kinds' order; none
// if they may create no tenant. A campaign only by a platform
// administrator: self-service offers none until the election lawyer agrees
// (decisions 0047 and 0067).
func (s *Service) CreatableKinds(ctx context.Context, user auth.User) ([]Kind, error) {
	may, err := s.CanCreate(ctx, user)
	if err != nil || !may {
		return nil, err
	}
	out := make([]Kind, 0, len(Kinds))
	for _, k := range Kinds {
		if k != KindCampaign || user.PlatformAdmin {
			out = append(out, k)
		}
	}
	return out, nil
}

// MayCreateKind reports whether the user may create a tenant of kind.
func (s *Service) MayCreateKind(ctx context.Context, user auth.User, kind Kind) (bool, error) {
	kinds, err := s.CreatableKinds(ctx, user)
	return slices.Contains(kinds, kind), err
}

// Creation is what GET /v1/me says about creating workspaces: whether
// the user may create one now, within the day's limit, and of which
// kinds.
func (s *Service) Creation(ctx context.Context, user auth.User) (auth.WorkspaceCreation, error) {
	kinds, err := s.CreatableKinds(ctx, user)
	if err != nil {
		return auth.WorkspaceCreation{}, err
	}
	out := auth.WorkspaceCreation{Kinds: make([]string, len(kinds))}
	for i, k := range kinds {
		out.Kinds[i] = string(k)
	}
	if len(kinds) == 0 {
		return out, nil
	}
	if user.PlatformAdmin {
		out.Allowed = true
		return out, nil
	}
	if user.Email == nil {
		return out, nil
	}
	var made int32
	err = database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		made, err = tenantsdb.New(tx).CountWorkspaceCreationsSince(ctx, time.Now().Add(-CreationWindow))
		return err
	})
	if err != nil {
		return out, fmt.Errorf("tenants: counting the workspaces created today: %w", err)
	}
	out.Allowed = made < MaxCreationsPerDay
	return out, nil
}

// NewTenant is a tenant to create. Kind is required and can never be
// changed afterwards. DefaultLocale may be empty: the setup's one language
// if it has one, else English. TimeZone may be empty: the province's, else
// DefaultTimeZone. Province and GovernmentLevel may be empty. Setup, if
// set, applies a starter set (decision 0066).
type NewTenant struct {
	Name            string
	Kind            Kind
	DefaultLocale   string
	TimeZone        string
	Province        string
	GovernmentLevel string
	Setup           *Setup
}

// Create makes a tenant with the user as its owner. The tenant, the
// owner's membership, the starter set and the audit events are written in
// one transaction.
func (s *Service) Create(ctx context.Context, user auth.User, n NewTenant) (Membership, error) {
	kinds, err := s.CreatableKinds(ctx, user)
	if err != nil {
		return Membership{}, err
	}
	if len(kinds) == 0 {
		return Membership{}, ErrForbidden
	}
	if !user.PlatformAdmin && user.Email == nil {
		return Membership{}, ErrEmailNotVerified
	}
	name, err := validName(n.Name)
	if err != nil {
		return Membership{}, err
	}
	kind := n.Kind
	if err := validKind(kind); err != nil {
		return Membership{}, err
	}
	if !slices.Contains(kinds, kind) {
		return Membership{}, ErrForbidden
	}
	var sections []Section
	if n.Setup != nil {
		if s.setup == nil {
			return Membership{}, &InvalidError{Field: "setup", Message: "setup is not available on this server."}
		}
		planned, err := s.setup.Plan(kind, *n.Setup)
		if err != nil {
			return Membership{}, err
		}
		if sections, err = validSections(planned); err != nil {
			return Membership{}, fmt.Errorf("tenants: the setup chose sections that do not exist: %w", err)
		}
	}
	defaultLocale := n.DefaultLocale
	if defaultLocale == "" && n.Setup != nil && len(n.Setup.Languages) == 1 {
		defaultLocale = n.Setup.Languages[0]
	}
	if defaultLocale == "" {
		defaultLocale = "en"
	}
	if err := validLocale(defaultLocale); err != nil {
		return Membership{}, err
	}
	var province, level *string
	if n.Province != "" {
		if err := validProvince(n.Province); err != nil {
			return Membership{}, err
		}
		province = &n.Province
	}
	if n.GovernmentLevel != "" {
		if err := validGovernmentLevel(kind, n.GovernmentLevel); err != nil {
			return Membership{}, err
		}
		level = &n.GovernmentLevel
	}
	timeZone := n.TimeZone
	if timeZone == "" {
		timeZone = DefaultTimeZone
		if zone, ok := ZoneOfProvince(n.Province); ok {
			timeZone = zone
		}
	}
	if err := validTimeZone(timeZone); err != nil {
		return Membership{}, err
	}

	for range slugAttempts {
		// The caller chooses the id so that the transaction can act as
		// the new tenant while creating it: that is what lets the insert
		// return its row and the first membership pass its policy.
		id, err := uuid.NewV7()
		if err != nil {
			return Membership{}, fmt.Errorf("tenants: generating an id: %w", err)
		}
		var (
			created tenantsdb.Tenant
			owner   tenantsdb.Membership
		)
		err = database.WithTenant(ctx, s.db, id, user.ID, func(tx pgx.Tx) error {
			q := tenantsdb.New(tx)
			trials, spent, err := s.selfServeLimits(ctx, q, user)
			if err != nil {
				return err
			}
			now := time.Now()
			billing := newBilling(trials, kind, now)
			if spent && billing.Status == BillingTrial {
				// Only a person's first workspace gets a trial (decision
				// 0067): a later one starts with it over, read-only until
				// paid for, never comped.
				ended := now.UTC().Truncate(time.Microsecond)
				billing.TrialEndsAt = &ended
			}
			created, err = q.CreateTenant(ctx, tenantsdb.CreateTenantParams{
				ID: id, Name: name, Slug: s.opts.NewSlug(name), Kind: string(kind), DefaultLocale: defaultLocale,
				TimeZone: timeZone, BillingStatus: string(billing.Status), TrialEndsAt: billing.TrialEndsAt,
				Sections: sectionStrings(sections), Province: province, GovernmentLevel: level,
			})
			if err != nil {
				return err
			}
			if err := q.RecordWorkspaceCreation(ctx, tenantsdb.RecordWorkspaceCreationParams{
				TenantID: id, Trial: billing.Status == BillingTrial && !spent,
			}); err != nil {
				return err
			}
			if !s.opts.SelfServe && !user.PlatformAdmin {
				// Their invitation to Writ makes one workspace.
				used, err := q.UseWorkspaceInvitation(ctx)
				if err != nil {
					return err
				}
				if !used {
					return ErrForbidden
				}
			}
			owner, err = q.CreateMembership(ctx, tenantsdb.CreateMembershipParams{
				TenantID: id, UserID: user.ID, Role: string(RoleOwner), Status: "active",
			})
			if err != nil {
				return err
			}
			err = audit.Record(ctx, tx, audit.Event{
				TenantID: id, ActorUserID: user.ID,
				Action: "tenant.created", EntityType: "tenant", EntityID: id,
				// Settings, not personal data: the kind and the clock.
				Metadata: map[string]any{"kind": kind, "time_zone": timeZone},
			})
			if err != nil || n.Setup == nil {
				return err
			}
			return s.setup.Apply(ctx, tx, user, fromRow(created), *n.Setup)
		})
		if isSlugCollision(err) {
			// Never reported to the caller: try another suffix.
			continue
		}
		if err != nil {
			return Membership{}, fmt.Errorf("tenants: creating the tenant: %w", err)
		}
		return Membership{Tenant: fromRow(created), MemberID: owner.ID, Role: RoleOwner}, nil
	}
	return Membership{}, errors.New("tenants: could not generate a unique slug")
}

// selfServeLimits applies the limits on self-service inside the creating
// transaction (decision 0067): someone who is not a platform administrator
// creates at most MaxCreationsPerDay workspaces in a day, and only their
// first gets a trial. It answers whether trials are on, and whether this
// person has had theirs already.
// Concurrent creations by one person wait for each other.
func (s *Service) selfServeLimits(ctx context.Context, q *tenantsdb.Queries, user auth.User) (trials, spent bool, err error) {
	if user.PlatformAdmin {
		return s.opts.Trials, false, nil
	}
	if err := q.LockWorkspaceCreations(ctx); err != nil {
		return false, false, err
	}
	made, err := q.CountWorkspaceCreationsSince(ctx, time.Now().Add(-CreationWindow))
	if err != nil {
		return false, false, err
	}
	if made >= MaxCreationsPerDay {
		return false, false, ErrWorkspaceLimit
	}
	if !s.opts.Trials {
		return false, false, nil
	}
	had, err := q.HadTrial(ctx)
	return true, had, err
}

func isSlugCollision(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == slugConstraint
}

// Resolve is the membership check behind every tenant-scoped request. It
// returns the tenant and the user's role, or ErrNotFound unless the user
// is an active member of a tenant that has not been deleted.
//
// It runs as the user, before any tenant is trusted: row-level security
// shows a user only their own memberships and the tenants those lead to.
func (s *Service) Resolve(ctx context.Context, user auth.User, tenantID uuid.UUID) (Membership, error) {
	var row tenantsdb.ResolveTenantForCurrentUserRow
	err := database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		row, err = tenantsdb.New(tx).ResolveTenantForCurrentUser(ctx, tenantID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Membership{}, ErrNotFound
	}
	if err != nil {
		return Membership{}, fmt.Errorf("tenants: resolving the tenant: %w", err)
	}
	return Membership{Tenant: fromRow(row.Tenant), MemberID: row.MemberID, Role: Role(row.Role)}, nil
}

// List returns one page of the tenants the user is an active member of,
// oldest first, and the cursor for the next page ("" on the last page).
// limit of 0 means DefaultPageSize.
func (s *Service) List(ctx context.Context, user auth.User, cursor string, limit int) ([]Membership, string, error) {
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	limit = min(limit, MaxPageSize)

	var rows []tenantsdb.ListTenantsForCurrentUserRow
	err = database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		// One more than asked for, to learn whether there is a next page.
		rows, err = tenantsdb.New(tx).ListTenantsForCurrentUser(ctx, tenantsdb.ListTenantsForCurrentUserParams{
			After: after, PageSize: int32(limit) + 1, //nolint:gosec // limit is at most MaxPageSize
		})
		return err
	})
	if err != nil {
		return nil, "", fmt.Errorf("tenants: listing tenants: %w", err)
	}

	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = encodeCursor(rows[limit-1].Tenant.ID)
	}
	out := make([]Membership, len(rows))
	for i, row := range rows {
		out[i] = Membership{Tenant: fromRow(row.Tenant), MemberID: row.MemberID, Role: Role(row.Role)}
	}
	return out, next, nil
}

// TenantPatch changes a tenant; nil fields stay as they are.
type TenantPatch struct {
	Name, DefaultLocale, TimeZone *string
	ChecklistHidden               *bool
	// Sections replaces the sections the tenant shows (decision 0066).
	Sections                  *[]Section
	Province, GovernmentLevel *string
}

// Update changes the tenant. m is the caller's resolved membership and
// must hold TenantUpdate. The change and its audit event, which names the
// fields but not their values, are written in one transaction.
func (s *Service) Update(ctx context.Context, user auth.User, m Membership, p TenantPatch) (Membership, error) {
	if !m.Role.Can(TenantUpdate) {
		return Membership{}, ErrForbidden
	}
	if p == (TenantPatch{}) {
		return Membership{}, &InvalidError{Field: "name", Required: true,
			Message: "Send name, default_locale, time_zone, checklist_hidden, sections, province or government_level."}
	}
	name, defaultLocale, timeZone, checklistHidden := p.Name, p.DefaultLocale, p.TimeZone, p.ChecklistHidden
	var changed []string
	if name != nil {
		clean, err := validName(*name)
		if err != nil {
			return Membership{}, err
		}
		name = &clean
		changed = append(changed, "name")
	}
	if defaultLocale != nil {
		if err := validLocale(*defaultLocale); err != nil {
			return Membership{}, err
		}
		changed = append(changed, "default_locale")
	}
	if timeZone != nil {
		if err := validTimeZone(*timeZone); err != nil {
			return Membership{}, err
		}
		changed = append(changed, "time_zone")
	}
	if checklistHidden != nil {
		changed = append(changed, "checklist_hidden")
	}
	var sections []string
	if p.Sections != nil {
		chosen, err := validSections(*p.Sections)
		if err != nil {
			return Membership{}, err
		}
		// Never NULL: NULL leaves the column as it is.
		sections = append([]string{}, sectionStrings(chosen)...)
		changed = append(changed, "sections")
	}
	if p.Province != nil {
		if err := validProvince(*p.Province); err != nil {
			return Membership{}, err
		}
		changed = append(changed, "province")
	}
	if p.GovernmentLevel != nil {
		if err := validGovernmentLevel(m.Tenant.Kind, *p.GovernmentLevel); err != nil {
			return Membership{}, err
		}
		changed = append(changed, "government_level")
	}

	var updated tenantsdb.Tenant
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		updated, err = tenantsdb.New(tx).UpdateTenant(ctx, tenantsdb.UpdateTenantParams{
			Name: name, DefaultLocale: defaultLocale, TimeZone: timeZone, ChecklistHidden: optionalBool(checklistHidden),
			Sections: sections, Province: p.Province, GovernmentLevel: p.GovernmentLevel,
		})
		if err != nil {
			return err
		}
		// Which fields, not their values.
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "tenant.updated", EntityType: "tenant", EntityID: m.Tenant.ID,
			Metadata: map[string]any{"fields": changed},
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// Deleted between the membership check and the update.
		return Membership{}, ErrNotFound
	}
	if err != nil {
		return Membership{}, fmt.Errorf("tenants: updating the tenant: %w", err)
	}
	return Membership{Tenant: fromRow(updated), MemberID: m.MemberID, Role: m.Role}, nil
}

// optionalBool is b for a nullable query argument: NULL leaves the column as it is.
func optionalBool(b *bool) pgtype.Bool {
	if b == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *b, Valid: true}
}

func validTimeZone(zone string) error {
	if !slices.Contains(TimeZones, zone) {
		return &InvalidError{Field: "time_zone", Message: "time_zone must be one of Canada's time zones."}
	}
	return nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &InvalidError{Field: "name", Required: true, Message: "name is required."}
	case !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxNameRunes:
		return "", &InvalidError{Field: "name", Message: "name must be at most 200 characters."}
	}
	return name, nil
}

func validLocale(locale string) error {
	if locale != "en" && locale != "fr" {
		return &InvalidError{Field: "default_locale", Message: "default_locale must be en or fr."}
	}
	return nil
}

func fromRow(t tenantsdb.Tenant) Tenant {
	return Tenant{
		ID: t.ID, Name: t.Name, Slug: t.Slug, Kind: Kind(t.Kind), DefaultLocale: t.DefaultLocale,
		TimeZone: t.TimeZone, ChecklistHidden: t.ChecklistHiddenAt != nil,
		Billing:  billingFromRow(t.BillingStatus, t.TrialEndsAt, t.GraceEndsAt, t.SuspendedAt),
		Sections: sectionsFromRow(t.Sections), Province: deref(t.Province), GovernmentLevel: deref(t.GovernmentLevel),
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
