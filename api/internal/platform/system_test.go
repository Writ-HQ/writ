package platform

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

func TestJobCounts(t *testing.T) {
	got := jobCounts([]jobs.KindCount{
		{Kind: "mailing.send", State: jobs.StateAvailable, Jobs: 4},
		{Kind: "mailing.send", State: jobs.StateRetryable, Jobs: 1},
		{Kind: "mailing.send", State: jobs.StateDiscarded, Jobs: 3, LastDay: 2},
		{Kind: "export.write", State: jobs.StateCompleted, Jobs: 7, LastDay: 5},
		{Kind: "export.write", State: jobs.StateCancelled, Jobs: 1},
		{Kind: "export.write", State: "unknown", Jobs: 9},
	})
	want := map[oapi.AdminJobState][2]int64{
		oapi.AdminJobStateWaiting: {4, 0}, oapi.AdminJobStateRetrying: {1, 0}, oapi.AdminJobStateFailed: {3, 2},
		oapi.AdminJobStateCompleted: {7, 5}, oapi.AdminJobStateCancelled: {1, 0},
	}
	if len(got.ByState) != len(stateOrder) {
		t.Fatalf("by state = %+v, want every state", got.ByState)
	}
	for i, s := range got.ByState {
		if s.State != stateOrder[i] || [2]int64{s.Count, s.LastDay} != want[s.State] {
			t.Errorf("state %d = %+v, want %v", i, s, want[s.State])
		}
	}
	wantKinds := []oapi.AdminJobKindCount{
		{Kind: "export.write", CompletedDay: 5, CompletedWeek: 7},
		{Kind: "mailing.send", Waiting: 5, FailedDay: 2, FailedWeek: 3},
	}
	if len(got.ByKind) != len(wantKinds) {
		t.Fatalf("by kind = %+v", got.ByKind)
	}
	for i, k := range wantKinds {
		if got.ByKind[i] != k {
			t.Errorf("kind %d = %+v, want %+v", i, got.ByKind[i], k)
		}
	}
}

func TestEmailHealthRanksByShareOfTheLimits(t *testing.T) {
	ws := func(name string, sent, bounced, complained int64) messaging.WorkspaceEmail {
		return messaging.WorkspaceEmail{
			TenantID: uuid.New(), TenantName: name,
			Month: messaging.EmailCounts{Sent: sent, Bounced: bounced, Complained: complained},
			Week:  messaging.EmailCounts{Sent: sent / 2},
		}
	}
	got := emailHealth([]messaging.WorkspaceEmail{
		ws("Clean", 1000, 0, 0),
		ws("Bounces at the limit", 1000, 50, 0),     // 1.0 of the bounce limit
		ws("One complaint", 2000, 0, 1),             // 0.5 of the complaint limit
		ws("Many complaints", 1000, 0, 3),           // 3.0
		ws("A few bounces", 1000, 10, 0),            // 0.2
		ws("Some bounces", 100, 4, 0),               // 0.8
		ws("Fewer bounces, more mail", 10000, 1, 0), // 0.002
	})
	if got.Month != (oapi.AdminEmailCounts{Sent: 16100, Bounced: 65, Complained: 4}) || got.Week.Sent != 8050 {
		t.Errorf("totals = %+v / %+v", got.Month, got.Week)
	}
	var names []string
	for _, w := range got.Workspaces {
		names = append(names, w.Workspace.Name)
	}
	want := []string{"Many complaints", "Bounces at the limit", "Some bounces", "One complaint", "A few bounces"}
	if len(names) != len(want) {
		t.Fatalf("workspaces = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("workspaces = %v, want %v", names, want)
			break
		}
	}
}

func TestPurgeHealth(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	recent, old := now.Add(-30*time.Hour), now.Add(-40*time.Hour)
	if got := purgeHealth(nil, nil, now); !got.Overdue || got.LastSucceededAt != nil || got.Runs == nil {
		t.Errorf("never run = %+v, want overdue", got)
	}
	if got := purgeHealth(nil, &old, now); !got.Overdue {
		t.Error("a run 40 hours ago is not overdue")
	}
	runs := []purge.Run{{ID: uuid.New(), StartedAt: recent, FinishedAt: &recent, Outcome: purge.OutcomeSucceeded}, {ID: uuid.New(), StartedAt: now, Outcome: purge.OutcomeRunning}}
	got := purgeHealth(runs, &recent, now)
	if got.Overdue || len(got.Runs) != 2 || got.Runs[0].Counts == nil || got.Runs[1].FinishedAt != nil {
		t.Errorf("runs = %+v", got)
	}
}

func TestJobCursor(t *testing.T) {
	for _, id := range []int64{1, 42, 1 << 40} {
		got, err := decodeJobCursor(encodeJobCursor(id))
		if err != nil || got != id {
			t.Errorf("round trip of %d = %d, %v", id, got, err)
		}
	}
	for _, bad := range []string{"", "x", encodeCursor(uuid.New()), encodeJobCursor(0)} {
		if _, err := decodeJobCursor(bad); err == nil {
			t.Errorf("decodeJobCursor(%q) succeeded", bad)
		}
	}
}

func TestEveryJobStateHasAWord(t *testing.T) {
	for _, s := range []string{jobs.StateAvailable, jobs.StateScheduled, jobs.StateRunning, jobs.StateRetryable,
		jobs.StatePending, jobs.StateCompleted, jobs.StateDiscarded, jobs.StateCancelled} {
		word, ok := jobState[s]
		if !ok {
			t.Errorf("%s has no word", s)
			continue
		}
		if back, ok := riverState(word); !ok || back != s {
			t.Errorf("%s -> %s -> %s", s, word, back)
		}
	}
}
