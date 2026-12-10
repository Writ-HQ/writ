// Package today builds the Today screen: a few plain tasks for the caller
// and how the office is doing (PRD 6.6, decision 0016). It owns no tables;
// it asks the modules that hold the work: cases, and the team's tasks
// (decision 0055). While a workspace is being set up, owners and admins
// also get a getting-started checklist (checklist.go, decision 0053).
package today

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// MaxTasks is the most tasks Today shows: the PRD's "at most five".
const MaxTasks = 5

// PeriodDays is the length of the periods "how you're doing" compares.
const PeriodDays = 7

// Kind is a kind of task.
type Kind string

// The kinds, most pressing first.
const (
	MyCasesOverdue  Kind = "my_cases_overdue"
	MyTasksOverdue  Kind = "my_tasks_overdue"
	MyTasksDueToday Kind = "my_tasks_due_today"
	MyCasesQuiet    Kind = "my_cases_quiet"
	UnassignedCases Kind = "unassigned_cases"
	// MembershipsLapsed and MembershipsEnding are for the nonprofit pack
	// (decision 0062).
	MembershipsLapsed Kind = "memberships_lapsed"
	MembershipsEnding Kind = "memberships_ending"
)

// Task is one line on Today.
type Task struct {
	Kind  Kind
	Count int64
}

// Cases is what Today needs from the cases module.
type Cases interface {
	Attention(ctx context.Context, user auth.User, m tenants.Membership, assignee uuid.UUID) (overdue, quiet, unassigned int64, err error)
	CaseActivity(ctx context.Context, user auth.User, m tenants.Membership, days int) (cases.Activity, error)
}

// Tasks is what Today needs from the tasks module: the caller's open
// tasks due before today and due today.
type Tasks interface {
	Due(ctx context.Context, user auth.User, m tenants.Membership) (overdue, dueToday int64, err error)
}

// Memberships is what Today needs from the memberships module: how many
// memberships end within 30 days and ended in the last 30, or nothing for
// a role or workspace without memberships.
type Memberships interface {
	EndingAndLapsed(ctx context.Context, user auth.User, m tenants.Membership) (ending, lapsed int64, err error)
}

// Handler implements the Today operation of oapi.StrictServerInterface.
type Handler struct {
	cases Cases
	tasks Tasks
	setup *Setup
	// members is nil where memberships are not wired in (tests).
	members Memberships
}

// WithMemberships adds the membership lines.
func (h *Handler) WithMemberships(mm Memberships) *Handler {
	h.members = mm
	return h
}

// NewHandler returns a Handler.
func NewHandler(c Cases, t Tasks) *Handler {
	return &Handler{cases: c, tasks: t}
}

var (
	errNoUser       = errors.New("today: handler reached without an authenticated user")
	errNoMembership = errors.New("today: handler reached without a resolved tenant")
)

// GetToday returns the caller's Today.
func (h *Handler) GetToday(ctx context.Context, _ oapi.GetTodayRequestObject) (oapi.GetTodayResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	m, ok := tenants.MembershipFromContext(ctx)
	if !ok {
		return nil, errNoMembership
	}
	tasks, activity, err := h.build(ctx, user, m)
	if err != nil {
		return nil, err
	}
	steps, err := h.checklist(ctx, user, m)
	if err != nil {
		return nil, err
	}
	out := oapi.Today{Tasks: make([]oapi.TodayTask, len(tasks))}
	if steps != nil {
		list := make([]oapi.ChecklistItem, len(steps))
		for i, s := range steps {
			list[i] = oapi.ChecklistItem{Item: oapi.ChecklistItemKind(s.Item), Done: s.Done}
		}
		out.Checklist = &list
	}
	for i, t := range tasks {
		out.Tasks[i] = oapi.TodayTask{Kind: oapi.TodayTaskKind(t.Kind), Count: t.Count}
	}
	if activity != nil {
		out.Cases = &oapi.CaseFigures{
			PeriodDays: PeriodDays,
			Opened:     oapi.PeriodCount{ThisPeriod: activity.OpenedThis, LastPeriod: activity.OpenedLast},
			Closed:     oapi.PeriodCount{ThisPeriod: activity.ClosedThis, LastPeriod: activity.ClosedLast},
		}
	}
	return oapi.GetToday200JSONResponse(out), nil
}

// build gathers the caller's tasks, most pressing first and at most
// MaxTasks, and the case figures, nil when their role may not read cases.
// Task lines need people.read; case lines and figures need case.read.
func (h *Handler) build(ctx context.Context, user auth.User, m tenants.Membership) ([]Task, *cases.Activity, error) {
	var tasksOverdue, tasksToday int64
	if m.Role.Can(tenants.PersonRead) {
		var err error
		tasksOverdue, tasksToday, err = h.tasks.Due(ctx, user, m)
		if err != nil {
			return nil, nil, err
		}
	}
	var (
		overdue, quiet, unassigned int64
		activity                   *cases.Activity
	)
	if m.Role.Can(tenants.CaseRead) {
		var err error
		overdue, quiet, _, err = h.cases.Attention(ctx, user, m, user.ID)
		if err != nil {
			return nil, nil, err
		}
		_, _, unassigned, err = h.cases.Attention(ctx, user, m, uuid.Nil)
		if err != nil {
			return nil, nil, err
		}
		a, err := h.cases.CaseActivity(ctx, user, m, PeriodDays)
		if err != nil {
			return nil, nil, err
		}
		activity = &a
	}
	var ending, lapsed int64
	if h.members != nil {
		var err error
		if ending, lapsed, err = h.members.EndingAndLapsed(ctx, user, m); err != nil {
			return nil, nil, err
		}
	}
	tasks := []Task{}
	for _, t := range []Task{
		{MyCasesOverdue, overdue}, {MyTasksOverdue, tasksOverdue}, {MyTasksDueToday, tasksToday},
		{MyCasesQuiet, quiet}, {UnassignedCases, unassigned}, {MembershipsLapsed, lapsed}, {MembershipsEnding, ending},
	} {
		if t.Count > 0 {
			tasks = append(tasks, t)
		}
	}
	return atMost(tasks, MaxTasks), activity, nil
}

// atMost keeps the first n tasks, but never lets the case and task lines
// crowd out memberships: if any membership line would be dropped and none
// kept, the first takes the last place.
func atMost(tasks []Task, n int) []Task {
	if len(tasks) <= n {
		return tasks
	}
	kept := tasks[:n]
	for _, t := range kept {
		if t.Kind == MembershipsLapsed || t.Kind == MembershipsEnding {
			return kept
		}
	}
	for _, t := range tasks[n:] {
		if t.Kind == MembershipsLapsed || t.Kind == MembershipsEnding {
			kept[n-1] = t
			break
		}
	}
	return kept
}
