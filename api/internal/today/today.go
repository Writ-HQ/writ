// Package today builds the Today screen: a few plain tasks for the caller
// and how the office is doing (PRD 6.6, decision 0016). It owns no tables;
// it asks the modules that hold the work, today only cases. Messages and
// mailings will add their own tasks. While a workspace is being set up,
// owners and admins also get a getting-started checklist (checklist.go,
// decision 0049).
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
	MyCasesQuiet    Kind = "my_cases_quiet"
	UnassignedCases Kind = "unassigned_cases"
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

// Handler implements the Today operation of oapi.StrictServerInterface.
type Handler struct {
	cases Cases
	setup *Setup
}

// NewHandler returns a Handler.
func NewHandler(c Cases) *Handler {
	return &Handler{cases: c}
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
func (h *Handler) build(ctx context.Context, user auth.User, m tenants.Membership) ([]Task, *cases.Activity, error) {
	tasks := []Task{}
	if !m.Role.Can(tenants.CaseRead) {
		return tasks, nil, nil
	}
	overdue, quiet, _, err := h.cases.Attention(ctx, user, m, user.ID)
	if err != nil {
		return nil, nil, err
	}
	_, _, unassigned, err := h.cases.Attention(ctx, user, m, uuid.Nil)
	if err != nil {
		return nil, nil, err
	}
	activity, err := h.cases.CaseActivity(ctx, user, m, PeriodDays)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range []Task{{MyCasesOverdue, overdue}, {MyCasesQuiet, quiet}, {UnassignedCases, unassigned}} {
		if t.Count > 0 && len(tasks) < MaxTasks {
			tasks = append(tasks, t)
		}
	}
	return tasks, &activity, nil
}
