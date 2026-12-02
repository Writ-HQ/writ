package today

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

type fakeCases struct {
	mine, team [3]int64
	activity   cases.Activity
	err        error
	asked      []uuid.UUID
}

func (f *fakeCases) Attention(_ context.Context, _ auth.User, _ tenants.Membership, assignee uuid.UUID) (int64, int64, int64, error) {
	f.asked = append(f.asked, assignee)
	c := f.team
	if assignee != uuid.Nil {
		c = f.mine
	}
	return c[0], c[1], c[2], f.err
}

func (f *fakeCases) CaseActivity(context.Context, auth.User, tenants.Membership, int) (cases.Activity, error) {
	return f.activity, f.err
}

func TestTasks(t *testing.T) {
	user := auth.User{ID: uuid.New()}
	staff := tenants.Membership{Role: tenants.RoleStaff}

	f := &fakeCases{mine: [3]int64{2, 0, 0}, team: [3]int64{5, 4, 1}, activity: cases.Activity{OpenedThis: 3}}
	tasks, activity, err := (&Handler{cases: f}).build(context.Background(), user, staff)
	if err != nil {
		t.Fatal(err)
	}
	// Mine for overdue and quiet; the team's for unassigned. Nothing to
	// do is left out.
	want := []Task{{MyCasesOverdue, 2}, {UnassignedCases, 1}}
	if len(tasks) != len(want) || tasks[0] != want[0] || tasks[1] != want[1] {
		t.Errorf("tasks = %+v, want %+v", tasks, want)
	}
	if activity == nil || activity.OpenedThis != 3 {
		t.Errorf("activity = %+v", activity)
	}
	if len(f.asked) != 2 || f.asked[0] != user.ID || f.asked[1] != uuid.Nil {
		t.Errorf("asked for %v", f.asked)
	}

	// A volunteer gets nothing, and nothing is asked.
	v := &fakeCases{}
	tasks, activity, err = (&Handler{cases: v}).build(context.Background(), user, tenants.Membership{Role: tenants.RoleVolunteer})
	if err != nil || len(tasks) != 0 || tasks == nil || activity != nil || len(v.asked) != 0 {
		t.Errorf("volunteer = %+v, %+v, %v, asked %v", tasks, activity, err, v.asked)
	}

	// Errors pass through.
	broken := &fakeCases{err: errors.New("down")}
	if _, _, err := (&Handler{cases: broken}).build(context.Background(), user, staff); err == nil {
		t.Error("an error was swallowed")
	}
}

func TestKindsMatchTheContract(t *testing.T) {
	for _, k := range []Kind{MyCasesOverdue, MyCasesQuiet, UnassignedCases} {
		switch oapi.TodayTaskKind(k) {
		case oapi.MyCasesOverdue, oapi.MyCasesQuiet, oapi.UnassignedCases:
		default:
			t.Errorf("kind %s is not in the contract", k)
		}
	}
}
