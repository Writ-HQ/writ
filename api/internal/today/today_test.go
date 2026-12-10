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

type fakeTasks struct {
	overdue, today int64
	err            error
	asked          int
}

func (f *fakeTasks) Due(context.Context, auth.User, tenants.Membership) (int64, int64, error) {
	f.asked++
	return f.overdue, f.today, f.err
}

func TestTasks(t *testing.T) {
	user := auth.User{ID: uuid.New()}
	staff := tenants.Membership{Role: tenants.RoleStaff}

	f := &fakeCases{mine: [3]int64{2, 0, 0}, team: [3]int64{5, 4, 1}, activity: cases.Activity{OpenedThis: 3}}
	tasks, activity, err := (&Handler{cases: f, tasks: &fakeTasks{}}).build(context.Background(), user, staff)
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
	v, vt := &fakeCases{}, &fakeTasks{overdue: 1}
	tasks, activity, err = (&Handler{cases: v, tasks: vt}).build(context.Background(), user, tenants.Membership{Role: tenants.RoleVolunteer})
	if err != nil || len(tasks) != 0 || tasks == nil || activity != nil || len(v.asked) != 0 || vt.asked != 0 {
		t.Errorf("volunteer = %+v, %+v, %v, asked %v and %d", tasks, activity, err, v.asked, vt.asked)
	}

	// Errors pass through, from either module.
	broken := &fakeCases{err: errors.New("down")}
	if _, _, err := (&Handler{cases: broken, tasks: &fakeTasks{}}).build(context.Background(), user, staff); err == nil {
		t.Error("an error from cases was swallowed")
	}
	if _, _, err := (&Handler{cases: &fakeCases{}, tasks: &fakeTasks{err: errors.New("down")}}).build(context.Background(), user, staff); err == nil {
		t.Error("an error from tasks was swallowed")
	}
}

func TestTaskLines(t *testing.T) {
	user := auth.User{ID: uuid.New()}
	staff := tenants.Membership{Role: tenants.RoleStaff}

	// Tasks sit between overdue cases and quiet ones, and only five lines
	// show.
	f := &fakeCases{mine: [3]int64{1, 2, 0}, team: [3]int64{0, 0, 3}}
	tasks, _, err := (&Handler{cases: f, tasks: &fakeTasks{overdue: 4, today: 5}}).build(context.Background(), user, staff)
	if err != nil {
		t.Fatal(err)
	}
	want := []Task{{MyCasesOverdue, 1}, {MyTasksOverdue, 4}, {MyTasksDueToday, 5}, {MyCasesQuiet, 2}, {UnassignedCases, 3}}
	if len(tasks) != len(want) {
		t.Fatalf("tasks = %+v, want %+v", tasks, want)
	}
	for i := range want {
		if tasks[i] != want[i] {
			t.Errorf("tasks[%d] = %+v, want %+v", i, tasks[i], want[i])
		}
	}
}

type fakeMembers struct{ ending, lapsed int64 }

func (f fakeMembers) EndingAndLapsed(context.Context, auth.User, tenants.Membership) (int64, int64, error) {
	return f.ending, f.lapsed, nil
}

func TestMembershipLines(t *testing.T) {
	user := auth.User{ID: uuid.New()}
	staff := tenants.Membership{Role: tenants.RoleStaff}
	full := &fakeCases{mine: [3]int64{1, 2, 0}, team: [3]int64{0, 0, 3}}

	// Five case and task lines leave no room, but a membership line still
	// takes the last place: the first one there is.
	h := (&Handler{cases: full, tasks: &fakeTasks{overdue: 4, today: 5}}).WithMemberships(fakeMembers{ending: 6, lapsed: 7})
	tasks, _, err := h.build(context.Background(), user, staff)
	if err != nil {
		t.Fatal(err)
	}
	want := []Task{{MyCasesOverdue, 1}, {MyTasksOverdue, 4}, {MyTasksDueToday, 5}, {MyCasesQuiet, 2}, {MembershipsLapsed, 7}}
	if len(tasks) != len(want) {
		t.Fatalf("tasks = %+v, want %+v", tasks, want)
	}
	for i := range want {
		if tasks[i] != want[i] {
			t.Errorf("tasks[%d] = %+v, want %+v", i, tasks[i], want[i])
		}
	}

	// With room, both show, lapsed first.
	h = (&Handler{cases: &fakeCases{}, tasks: &fakeTasks{}}).WithMemberships(fakeMembers{ending: 6, lapsed: 7})
	if tasks, _, err = h.build(context.Background(), user, staff); err != nil ||
		len(tasks) != 2 || tasks[0] != (Task{MembershipsLapsed, 7}) || tasks[1] != (Task{MembershipsEnding, 6}) {
		t.Errorf("tasks = %+v (%v)", tasks, err)
	}
}

func TestKindsMatchTheContract(t *testing.T) {
	for _, k := range []Kind{MyCasesOverdue, MyTasksOverdue, MyTasksDueToday, MyCasesQuiet, UnassignedCases} {
		switch oapi.TodayTaskKind(k) {
		case oapi.MyCasesOverdue, oapi.MyTasksOverdue, oapi.MyTasksDueToday, oapi.MyCasesQuiet, oapi.UnassignedCases:
		default:
			t.Errorf("kind %s is not in the contract", k)
		}
	}
}
