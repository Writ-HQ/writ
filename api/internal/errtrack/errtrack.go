// Package errtrack keeps Writ's own record of errors (decision 0080): what
// errreport sends to the error tracker, grouped by fingerprint in
// error_groups and error_events, which this module owns. It keeps only
// what errreport captures as safe (an error's type, its safe summary and
// its stack's functions and lines), where it happened, and the ids of the
// workspace and account. Never an error's own text, a request or a body.
package errtrack

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack/errtrackdb"
)

// The programs that report.
const (
	ServiceAPI    = "api"
	ServiceWorker = "worker"
	ServiceWeb    = "web"
)

// Limits on what is kept, as the tables check.
const (
	maxType    = 200
	maxSummary = 200
	maxRoute   = 300
	maxJobKind = 100
	maxRelease = 100
	maxEnv     = 40
	maxRequest = 100
	maxFrame   = 300
)

// fingerprintFrames is how many of the stack's innermost frames of Writ's
// own code tell one error from another. Lines are left out, so an edit
// elsewhere in a file does not split a group.
const fingerprintFrames = 8

// Occurrence is one error, as it is kept.
type Occurrence struct {
	Service     string
	Captured    errreport.Captured
	Route       string
	JobKind     string
	Release     string
	Environment string
	RequestID   string
	Status      int
	TenantID    uuid.UUID
	UserID      uuid.UUID
}

// Fingerprint groups occurrences: the program, level, type, summary,
// route, job kind and the innermost functions of Writ's own code.
func (o Occurrence) Fingerprint() []byte {
	var b strings.Builder
	for _, part := range []string{o.Service, o.Captured.Level, o.Captured.Type, o.Captured.Summary, o.Route, o.JobKind} {
		b.WriteString(part)
		b.WriteByte(0)
	}
	n := 0
	for i := len(o.Captured.Frames) - 1; i >= 0 && n < fingerprintFrames; i-- {
		if f := o.Captured.Frames[i]; f.InApp {
			b.WriteString(f.Function)
			b.WriteByte(0)
			n++
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return sum[:]
}

func clip(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// Record keeps one occurrence and returns its group's id. db is any
// connection of the application: record_error needs no transaction
// settings.
func Record(ctx context.Context, db errtrackdb.DBTX, o Occurrence) (uuid.UUID, error) {
	switch o.Service {
	case ServiceAPI, ServiceWorker, ServiceWeb:
	default:
		return uuid.Nil, fmt.Errorf("errtrack: unknown service %q", o.Service)
	}
	c := o.Captured
	if c.Level != errreport.LevelError && c.Level != errreport.LevelPanic {
		return uuid.Nil, fmt.Errorf("errtrack: unknown level %q", c.Level)
	}
	if c.Type == "" {
		c.Type = "unknown"
	}
	frames := make([]errreport.Frame, 0, len(c.Frames))
	for _, f := range c.Frames {
		frames = append(frames, errreport.Frame{Function: clip(f.Function, maxFrame), File: clip(f.File, maxFrame), Line: max(f.Line, 0), InApp: f.InApp})
	}
	if len(frames) > 50 {
		frames = frames[len(frames)-50:]
	}
	encoded, err := json.Marshal(frames)
	if err != nil {
		return uuid.Nil, fmt.Errorf("errtrack: encoding the stack: %w", err)
	}
	o.Captured = c
	params := errtrackdb.RecordErrorParams{
		Fingerprint: o.Fingerprint(),
		Service:     o.Service,
		Level:       c.Level,
		ErrorType:   clip(c.Type, maxType),
		Summary:     clip(c.Summary, maxSummary),
		Route:       clip(o.Route, maxRoute),
		JobKind:     clip(o.JobKind, maxJobKind),
		Release:     clip(o.Release, maxRelease),
		Environment: clip(o.Environment, maxEnv),
		RequestID:   clip(o.RequestID, maxRequest),
		TenantID:    uuid.NullUUID{UUID: o.TenantID, Valid: o.TenantID != uuid.Nil},
		UserID:      uuid.NullUUID{UUID: o.UserID, Valid: o.UserID != uuid.Nil},
		Frames:      encoded,
	}
	if o.Status >= 100 && o.Status <= 599 {
		params.StatusCode = pgtype.Int4{Int32: int32(o.Status), Valid: true} //nolint:gosec // bounded above
	}
	id, err := errtrackdb.New(db).RecordError(ctx, params)
	if err != nil {
		return uuid.Nil, fmt.Errorf("errtrack: recording: %w", err)
	}
	return id, nil
}

// Statuses of a group.
const (
	StatusOpen     = "open"
	StatusResolved = "resolved"
	StatusIgnored  = "ignored"
)

// ErrNoSuchGroup is a group id that is not recorded.
var ErrNoSuchGroup = errors.New("errtrack: no such error")

// Group is one kind of error, as the admin panel lists it.
type Group struct {
	ID          uuid.UUID
	Service     string
	Level       string
	Type        string
	Summary     string
	Route       string
	JobKind     string
	Status      string
	Occurrences int64
	FirstSeen   time.Time
	LastSeen    time.Time
	// LastDay and LastWeek are the occurrences kept in each: at most 100
	// an hour.
	LastDay, LastWeek int64
}

// Filter narrows the list of groups; empty fields do not.
type Filter struct {
	Status, Service string
}

// Cursor is where a page of groups ends.
type Cursor struct {
	LastSeen time.Time
	ID       uuid.UUID
}

// Groups returns up to limit groups, last seen first, after the cursor
// when it is not nil. tx must come from database.WithUser for a platform
// administrator.
func Groups(ctx context.Context, tx pgx.Tx, now time.Time, f Filter, after *Cursor, limit int) ([]Group, error) {
	p := errtrackdb.ListErrorGroupsParams{
		Day: now.Add(-24 * time.Hour), Week: now.Add(-7 * 24 * time.Hour),
		RowLimit: int32(limit), //nolint:gosec // callers bound the page size
	}
	if f.Status != "" {
		p.Status = &f.Status
	}
	if f.Service != "" {
		p.Service = &f.Service
	}
	if after != nil {
		p.AfterSeen = &after.LastSeen
		p.AfterID = uuid.NullUUID{UUID: after.ID, Valid: true}
	}
	rows, err := errtrackdb.New(tx).ListErrorGroups(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("errtrack: listing: %w", err)
	}
	out := make([]Group, len(rows))
	for i, r := range rows {
		out[i] = Group{
			ID: r.ID, Service: r.Service, Level: r.Level, Type: r.ErrorType, Summary: r.Summary, Route: r.Route, JobKind: r.JobKind,
			Status: r.Status, Occurrences: r.Occurrences, FirstSeen: r.FirstSeenAt, LastSeen: r.LastSeenAt, LastDay: r.LastDay, LastWeek: r.LastWeek,
		}
	}
	return out, nil
}

// GroupByID returns one group, or ErrNoSuchGroup.
func GroupByID(ctx context.Context, tx pgx.Tx, now time.Time, id uuid.UUID) (Group, error) {
	r, err := errtrackdb.New(tx).GetErrorGroup(ctx, errtrackdb.GetErrorGroupParams{
		ID: id, Day: now.Add(-24 * time.Hour), Week: now.Add(-7 * 24 * time.Hour),
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Group{}, ErrNoSuchGroup
	case err != nil:
		return Group{}, fmt.Errorf("errtrack: reading: %w", err)
	}
	return Group{
		ID: r.ID, Service: r.Service, Level: r.Level, Type: r.ErrorType, Summary: r.Summary, Route: r.Route, JobKind: r.JobKind,
		Status: r.Status, Occurrences: r.Occurrences, FirstSeen: r.FirstSeenAt, LastSeen: r.LastSeenAt, LastDay: r.LastDay, LastWeek: r.LastWeek,
	}, nil
}

// Event is one occurrence kept.
type Event struct {
	ID          uuid.UUID
	OccurredAt  time.Time
	Release     string
	Environment string
	RequestID   string
	Status      int // 0 when none
	TenantID    uuid.UUID
	UserID      uuid.UUID
	Frames      []errreport.Frame
}

// Events returns a group's latest limit occurrences, newest first.
func Events(ctx context.Context, tx pgx.Tx, groupID uuid.UUID, limit int) ([]Event, error) {
	rows, err := errtrackdb.New(tx).ListErrorEvents(ctx, errtrackdb.ListErrorEventsParams{
		GroupID: groupID, RowLimit: int32(limit), //nolint:gosec // callers bound it
	})
	if err != nil {
		return nil, fmt.Errorf("errtrack: listing occurrences: %w", err)
	}
	out := make([]Event, len(rows))
	for i, r := range rows {
		e := Event{
			ID: r.ID, OccurredAt: r.OccurredAt, Release: r.Release, Environment: r.Environment, RequestID: r.RequestID,
			Status: int(r.StatusCode.Int32), TenantID: r.TenantID.UUID, UserID: r.UserID.UUID,
		}
		if err := json.Unmarshal(r.Frames, &e.Frames); err != nil {
			return nil, fmt.Errorf("errtrack: reading a stack: %w", err)
		}
		out[i] = e
	}
	return out, nil
}

// Change is a group's status before SetStatus, and its type.
type Change struct {
	Was, Type string
}

// SetStatus changes a group's status and returns what it was, or
// ErrNoSuchGroup. tx must come from database.WithUser for a platform
// administrator.
func SetStatus(ctx context.Context, tx pgx.Tx, id uuid.UUID, status string) (Change, error) {
	switch status {
	case StatusOpen, StatusResolved, StatusIgnored:
	default:
		return Change{}, fmt.Errorf("errtrack: unknown status %q", status)
	}
	q := errtrackdb.New(tx)
	row, err := q.LockErrorGroup(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Change{}, ErrNoSuchGroup
	case err != nil:
		return Change{}, fmt.Errorf("errtrack: locking: %w", err)
	}
	c := Change{Was: row.Status, Type: row.ErrorType}
	if c.Was == status {
		return c, nil
	}
	if err := q.SetErrorGroupStatus(ctx, errtrackdb.SetErrorGroupStatusParams{ID: id, Status: status}); err != nil {
		return Change{}, fmt.Errorf("errtrack: changing the status: %w", err)
	}
	return c, nil
}

// Counts are how many groups were first seen since a time, and how many
// are open.
type Counts struct {
	NewSince, Open int64
}

// CountGroups counts groups for the overview.
func CountGroups(ctx context.Context, tx pgx.Tx, since time.Time) (Counts, error) {
	r, err := errtrackdb.New(tx).CountErrorGroups(ctx, since)
	if err != nil {
		return Counts{}, fmt.Errorf("errtrack: counting: %w", err)
	}
	return Counts{NewSince: r.NewSince, Open: r.Open}, nil
}

// Kept is how long occurrences are kept.
const Kept = 90 * 24 * time.Hour

// Purge removes occurrences older than before, then groups last seen
// before it with none left. tx must come from database.WithPurge.
func Purge(ctx context.Context, tx pgx.Tx, before time.Time) (events, groups int64, err error) {
	q := errtrackdb.New(tx)
	if events, err = q.PurgeErrorEvents(ctx, before); err != nil {
		return 0, 0, fmt.Errorf("errtrack: purging occurrences: %w", err)
	}
	if groups, err = q.PurgeErrorGroups(ctx, before); err != nil {
		return 0, 0, fmt.Errorf("errtrack: purging errors: %w", err)
	}
	return events, groups, nil
}

// Alert is an error to tell platform administrators about: new, or
// reopened since they were last told.
type Alert struct {
	Group
	Reopened bool
}

// TakeAlerts marks every open error that is new, or reopened since its
// last alert, as alerted and returns them, last seen first. Within tx, so
// that a failed send can roll the marks back. Errors ignored are never
// returned.
func TakeAlerts(ctx context.Context, tx pgx.Tx) ([]Alert, error) {
	rows, err := errtrackdb.New(tx).TakeErrorAlerts(ctx)
	if err != nil {
		return nil, fmt.Errorf("errtrack: taking alerts: %w", err)
	}
	out := make([]Alert, len(rows))
	for i, r := range rows {
		out[i] = Alert{Group: Group{
			ID: r.ID, Service: r.Service, Level: r.Level, Type: r.ErrorType, Summary: r.Summary, Route: r.Route, JobKind: r.JobKind,
			Status: StatusOpen, Occurrences: r.Occurrences, LastSeen: r.LastSeenAt,
		}, Reopened: r.Reopened}
	}
	slices.SortFunc(out, func(a, b Alert) int {
		if c := b.LastSeen.Compare(a.LastSeen); c != 0 {
			return c
		}
		return strings.Compare(b.ID.String(), a.ID.String())
	})
	return out, nil
}

// AdminIDs are the platform administrators the alerts go to: those whose
// accounts are neither locked nor closed.
func AdminIDs(ctx context.Context, db errtrackdb.DBTX) ([]uuid.UUID, error) {
	ids, err := errtrackdb.New(db).PlatformAdminIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("errtrack: listing platform administrators: %w", err)
	}
	return ids, nil
}
