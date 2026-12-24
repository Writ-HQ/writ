// Package tasks is the tasks module (decision 0055): the team's to-dos,
// about a person or not, with whom they are for and the day they are due.
//
// It is a shared list: owners, admins and staff (PersonRead to see,
// PersonWrite to change) add, change, finish and delete any task. A task
// is for an active member who works with people, or for no one. Titles and
// notes may name people: never log them.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tasks/tasksdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps.
const (
	MaxTitleRunes   = 200
	MaxNotesRunes   = 5000
	DefaultPageSize = 50
	MaxPageSize     = 100
)

var (
	// ErrNotFound means the task does not exist in the tenant, or has been
	// deleted.
	ErrNotFound = errors.New("tasks: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("tasks: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("tasks: invalid cursor")
)

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "tasks: " + e.Message }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Teammate is a member of the team as a task shows them. DisplayName is
// empty for someone no longer on the team.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Person is who a task is about. A deleted person has no names.
type Person struct {
	ID                  uuid.UUID
	FirstName, LastName string
	Deleted             bool
}

// Task is one of the team's to-dos.
type Task struct {
	ID        uuid.UUID
	Title     string
	Notes     string
	Person    *Person
	Assignee  *Teammate
	DueOn     *time.Time
	Overdue   bool
	DoneAt    *time.Time
	DoneBy    *Teammate
	CreatedBy *Teammate
	CreatedAt time.Time
	UpdatedAt time.Time
}

// New is a task as sent. A nil AssigneeID means the caller.
type New struct {
	Title      string
	Notes      string
	PersonID   *uuid.UUID
	AssigneeID *uuid.UUID
	DueOn      *time.Time
}

// Patch is a change to a task: nil fields stay, and the Clear ones empty.
type Patch struct {
	Title         *string
	Notes         *string
	PersonID      *uuid.UUID
	AssigneeID    *uuid.UUID
	DueOn         *time.Time
	Done          *bool
	ClearPerson   bool
	ClearAssignee bool
	ClearDueOn    bool
}

// Filter chooses tasks to list.
type Filter struct {
	Done       bool
	AssigneeID *uuid.UUID
	Unassigned bool
	PersonID   *uuid.UUID
	// Overdue and DueToday are for open tasks, on the tenant's clock.
	Overdue  bool
	DueToday bool
}

// Service implements the tasks module.
type Service struct {
	db  database.Beginner
	now func() time.Time
}

// NewService returns a Service.
func NewService(db database.Beginner) *Service {
	return NewServiceWithClock(db, time.Now)
}

// NewServiceWithClock returns a Service whose "today" comes from now, for
// tests.
func NewServiceWithClock(db database.Beginner, now func() time.Time) *Service {
	return &Service{db: db, now: now}
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// List returns one page of tasks and the cursor for the next, "" on the
// last.
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, f Filter, cursor string, limit int) ([]Task, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	today := m.Tenant.Today(s.now())
	var (
		out  []Task
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := tasksdb.New(tx)
		if after != uuid.Nil {
			ok, err := q.TaskExists(ctx, after)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		assignee, person := nullID(f.AssigneeID), nullID(f.PersonID)
		size := int32(limit) + 1 //nolint:gosec // at most MaxPageSize+1
		var rows []tasksdb.Task
		var err error
		if f.Done {
			rows, err = q.ListDoneTasks(ctx, tasksdb.ListDoneTasksParams{
				Unassigned: f.Unassigned, AssigneeID: assignee, PersonID: person, After: after, PageSize: size,
			})
		} else {
			p := tasksdb.ListOpenTasksParams{Unassigned: f.Unassigned, AssigneeID: assignee, PersonID: person, After: after, PageSize: size}
			if f.Overdue {
				p.DueBefore = &today
			}
			if f.DueToday {
				p.DueOn = &today
			}
			rows, err = q.ListOpenTasks(ctx, p)
		}
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out, err = load(ctx, tx, rows, today)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing tasks", err)
	}
	return out, next, nil
}

// Get returns a live task.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Task, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return Task{}, err
	}
	var out Task
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := tasksdb.New(tx).GetTask(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return Task{}, wrap("reading a task", err)
	}
	return out, nil
}

// Create adds a task, for the caller unless it names someone else.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, in New) (Task, error) {
	var out Task
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = s.CreateTx(ctx, tx, user, m, in)
		return err
	})
	if err != nil {
		return Task{}, wrap("adding a task", err)
	}
	return out, nil
}

// CreateTx is Create inside the caller's tenant transaction.
func (s *Service) CreateTx(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, in New) (Task, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Task{}, err
	}
	title, err := validTitle(in.Title)
	if err != nil {
		return Task{}, err
	}
	notes, err := validNotes(in.Notes)
	if err != nil {
		return Task{}, err
	}
	if err := validDay(in.DueOn); err != nil {
		return Task{}, err
	}
	assignee := user.ID
	if in.AssigneeID != nil {
		assignee = *in.AssigneeID
	}
	if err := checkPerson(ctx, tx, in.PersonID); err != nil {
		return Task{}, err
	}
	if err := checkAssignee(ctx, tx, assignee); err != nil {
		return Task{}, err
	}
	row, err := tasksdb.New(tx).CreateTask(ctx, tasksdb.CreateTaskParams{
		Title: title, Notes: notes, PersonID: nullID(in.PersonID), AssigneeID: uuid.NullUUID{UUID: assignee, Valid: true},
		DueOn: in.DueOn, CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if err != nil {
		return Task{}, err
	}
	return loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
}

// Update changes a task, or marks it done or open again.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p Patch) (Task, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Task{}, err
	}
	if (p.ClearPerson && p.PersonID != nil) || (p.ClearAssignee && p.AssigneeID != nil) || (p.ClearDueOn && p.DueOn != nil) {
		return Task{}, invalid("clear", "clear cannot name a field that is also being set.")
	}
	var out Task
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := tasksdb.New(tx)
		row, err := q.GetTaskForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		params := tasksdb.UpdateTaskParams{
			ID: id, Title: row.Title, Notes: row.Notes, PersonID: row.PersonID, AssigneeID: row.AssigneeID,
			DueOn: row.DueOn, DoneAt: row.DoneAt, DoneBy: row.DoneBy,
		}
		if p.Title != nil {
			if params.Title, err = validTitle(*p.Title); err != nil {
				return err
			}
		}
		if p.Notes != nil {
			if params.Notes, err = validNotes(*p.Notes); err != nil {
				return err
			}
		}
		if p.PersonID != nil {
			if err := checkPerson(ctx, tx, p.PersonID); err != nil {
				return err
			}
			params.PersonID = nullID(p.PersonID)
		}
		if p.ClearPerson {
			params.PersonID = uuid.NullUUID{}
		}
		if p.AssigneeID != nil {
			if err := checkAssignee(ctx, tx, *p.AssigneeID); err != nil {
				return err
			}
			params.AssigneeID = nullID(p.AssigneeID)
		}
		if p.ClearAssignee {
			params.AssigneeID = uuid.NullUUID{}
		}
		if p.DueOn != nil {
			if err := validDay(p.DueOn); err != nil {
				return err
			}
			params.DueOn = p.DueOn
		}
		if p.ClearDueOn {
			params.DueOn = nil
		}
		if p.Done != nil && *p.Done != (row.DoneAt != nil) {
			if *p.Done {
				now := s.now()
				params.DoneAt, params.DoneBy = &now, uuid.NullUUID{UUID: user.ID, Valid: true}
			} else {
				params.DoneAt, params.DoneBy = nil, uuid.NullUUID{}
			}
		}
		row, err = q.UpdateTask(ctx, params)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return Task{}, wrap("changing a task", err)
	}
	return out, nil
}

// Delete deletes a task, and records that in the audit log by id only.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := tasksdb.New(tx).DeleteTask(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "task.deleted", EntityType: "task", EntityID: id,
		})
	})
	if err != nil {
		return wrap("deleting a task", err)
	}
	return nil
}

// Due counts a member's open tasks due before today and due today, on the
// tenant's clock, for Today.
func (s *Service) Due(ctx context.Context, user auth.User, m tenants.Membership) (overdue, dueToday int64, err error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return 0, 0, err
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := tasksdb.New(tx).CountDue(ctx, tasksdb.CountDueParams{
			Today: m.Tenant.Today(s.now()), AssigneeID: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		overdue, dueToday = row.Overdue, row.DueToday
		return err
	})
	if err != nil {
		return 0, 0, wrap("counting tasks due", err)
	}
	return overdue, dueToday, nil
}

func checkPerson(ctx context.Context, tx pgx.Tx, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	people, err := contacts.Names(ctx, tx, []uuid.UUID{*id})
	if err != nil {
		return err
	}
	if _, ok := people[*id]; !ok {
		return invalid("person_id", "person_id must be one of the tenant's people.")
	}
	return nil
}

// checkAssignee requires an active member of the team who works with
// people.
func checkAssignee(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	roles, err := tenants.ActiveRoles(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if role, ok := roles[id]; !ok || !role.Can(tenants.PersonWrite) {
		return invalid("assignee_id", "assignee_id must be a member of the team who works with people.")
	}
	return nil
}

func validTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", &InvalidError{Field: "title", Required: true, Message: "title is required."}
	}
	if utf8.RuneCountInString(s) > MaxTitleRunes || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", invalid("title", "title must be one line of at most %d characters.", MaxTitleRunes)
	}
	return s, nil
}

func validNotes(s string) (string, error) {
	s = strings.TrimSpace(s)
	bad := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }
	if utf8.RuneCountInString(s) > MaxNotesRunes || !utf8.ValidString(s) || strings.ContainsFunc(s, bad) {
		return "", invalid("notes", "notes must be text of at most %d characters.", MaxNotesRunes)
	}
	return s, nil
}

func validDay(d *time.Time) error {
	if d == nil {
		return nil
	}
	if d.Year() < 2000 || d.Year() > 2999 {
		return invalid("due_on", "due_on must be a day between 2000 and 2999.")
	}
	return nil
}

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func loadOne(ctx context.Context, tx pgx.Tx, row tasksdb.Task, today time.Time) (Task, error) {
	out, err := load(ctx, tx, []tasksdb.Task{row}, today)
	if err != nil {
		return Task{}, err
	}
	return out[0], nil
}

// load fills in the people and teammates of tasks.
func load(ctx context.Context, tx pgx.Tx, rows []tasksdb.Task, today time.Time) ([]Task, error) {
	var people, users []uuid.UUID
	for _, r := range rows {
		if r.PersonID.Valid {
			people = append(people, r.PersonID.UUID)
		}
		for _, u := range []uuid.NullUUID{r.AssigneeID, r.DoneBy, r.CreatedBy} {
			if u.Valid {
				users = append(users, u.UUID)
			}
		}
	}
	names, err := contacts.Names(ctx, tx, people)
	if err != nil {
		return nil, err
	}
	team, err := auth.People(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	mate := func(id uuid.NullUUID) *Teammate {
		if !id.Valid {
			return nil
		}
		return &Teammate{ID: id.UUID, DisplayName: team[id.UUID].DisplayName}
	}
	out := make([]Task, len(rows))
	for i, r := range rows {
		out[i] = Task{
			ID: r.ID, Title: r.Title, Notes: r.Notes, Assignee: mate(r.AssigneeID), DueOn: r.DueOn, DoneAt: r.DoneAt,
			DoneBy: mate(r.DoneBy), CreatedBy: mate(r.CreatedBy), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			Overdue: r.DoneAt == nil && r.DueOn != nil && r.DueOn.Before(today),
		}
		if r.PersonID.Valid {
			p := &Person{ID: r.PersonID.UUID, Deleted: true}
			if n, ok := names[r.PersonID.UUID]; ok {
				p.FirstName, p.LastName, p.Deleted = n.FirstName, n.LastName, false
			}
			out[i].Person = p
		}
	}
	return out, nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func wrap(doing string, err error) error {
	var inv *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) || errors.As(err, &inv) {
		return err
	}
	return fmt.Errorf("tasks: %s: %w", doing, err)
}
