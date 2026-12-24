package cases

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// MaxFound is the most cases Find counts.
const MaxFound = 20_000

// Order is how Find sorts what it shows.
type Order string

// The orders. OrderDue puts the earliest due date first, and cases with
// none last.
const (
	OrderNewest Order = "newest"
	OrderOldest Order = "oldest"
	OrderDue    Order = "due"
)

// Query is what Find looks for (decision 0102): Filter's conditions and
// more. The days are on the tenant's clock and both ends count.
type Query struct {
	Filter
	// Number, if not nil, is the one case with that number.
	Number *int64
	// PersonIDs, if not nil, keeps the cases of these people.
	PersonIDs            []uuid.UUID
	Overdue              bool
	OpenedFrom, OpenedTo *time.Time
	ClosedFrom, ClosedTo *time.Time
	Order                Order
}

// Tally is how many of the cases found share a topic or an assignee; an
// empty Name is those with none.
type Tally struct {
	ID    uuid.UUID
	Name  string
	Count int
}

// Found is every case a query matches: the first of them in full, and
// the counts of all of them.
type Found struct {
	Cases []Case
	Total int
	// People is how many different people the cases are about.
	People int
	// More means MaxFound was reached: the counts are of the newest only.
	More       bool
	ByStatus   map[Status]int
	ByTopic    []Tally
	ByAssignee []Tally
}

// Find counts every case that matches and returns the first show of them.
func (s *Service) Find(ctx context.Context, user auth.User, m tenants.Membership, f Query, show int) (Found, error) {
	return s.find(ctx, user, m, f, show, MaxFound)
}

func (s *Service) find(ctx context.Context, user auth.User, m tenants.Membership, f Query, show, most int) (Found, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return Found{}, err
	}
	today := m.Tenant.Today(s.now())
	params := casesdb.ListCasesParams{
		Unassigned: f.Unassigned, NeedsAttention: f.NeedsAttention, QuietDays: QuietDays, Today: today,
		PageSize:   int32(most) + 1, //nolint:gosec // most is at most MaxFound
		AssigneeID: nullID(f.AssigneeID), PersonID: nullID(f.PersonID), TopicID: nullID(f.TopicID), PersonIds: f.PersonIDs,
		OpenedFrom: dayStart(m.Tenant, f.OpenedFrom, 0), OpenedBefore: dayStart(m.Tenant, f.OpenedTo, 1),
		ClosedFrom: dayStart(m.Tenant, f.ClosedFrom, 0), ClosedBefore: dayStart(m.Tenant, f.ClosedTo, 1),
	}
	if f.Status != nil {
		if err := validStatus(*f.Status); err != nil {
			return Found{}, err
		}
		status := string(*f.Status)
		params.Status = &status
	}
	if f.Closed != nil {
		params.Closed = pgtype.Bool{Bool: *f.Closed, Valid: true}
	}
	if f.Number != nil {
		params.Number = pgtype.Int8{Int64: *f.Number, Valid: true}
	}
	if f.Overdue {
		params.OverdueOn = &today
	}
	out := Found{ByStatus: map[Status]int{}}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		rows, err := q.ListCases(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > most {
			rows, out.More = rows[:most], true
		}
		out.Total = len(rows)
		topics, assignees, people := map[uuid.UUID]int{}, map[uuid.UUID]int{}, map[uuid.UUID]bool{}
		for _, r := range rows {
			out.ByStatus[Status(r.Status)]++
			topics[r.TopicID.UUID]++
			assignees[r.AssigneeID.UUID]++
			people[r.PersonID] = true
		}
		out.People = len(people)
		topicNames := map[uuid.UUID]string{}
		if ids := ids(topics); len(ids) > 0 {
			named, err := q.ListTopicsByID(ctx, ids)
			if err != nil {
				return err
			}
			for _, t := range named {
				topicNames[t.ID] = t.Name
			}
		}
		team, err := auth.People(ctx, tx, ids(assignees))
		if err != nil {
			return err
		}
		out.ByTopic = tallies(topics, func(id uuid.UUID) string { return topicNames[id] })
		out.ByAssignee = tallies(assignees, func(id uuid.UUID) string { return team[id].DisplayName })

		switch f.Order {
		case OrderOldest:
			slices.Reverse(rows)
		case OrderDue:
			slices.SortStableFunc(rows, func(a, b casesdb.Case) int {
				switch {
				case a.DueOn == nil && b.DueOn == nil:
					return 0
				case a.DueOn == nil:
					return 1
				case b.DueOn == nil:
					return -1
				}
				return a.DueOn.Compare(*b.DueOn)
			})
		case OrderNewest, "":
		}
		out.Cases, err = s.load(ctx, tx, rows[:min(show, len(rows))], today)
		return err
	})
	if err != nil {
		return Found{}, wrap("finding cases", err)
	}
	return out, nil
}

// dayStart is when a day, plus some, begins on the tenant's clock.
func dayStart(t tenants.Tenant, day *time.Time, plus int) *time.Time {
	if day == nil {
		return nil
	}
	y, mo, d := day.Date()
	at := time.Date(y, mo, d+plus, 0, 0, 0, 0, t.Location())
	return &at
}

func ids(counts map[uuid.UUID]int) []uuid.UUID {
	var out []uuid.UUID
	for id := range counts {
		if id != uuid.Nil {
			out = append(out, id)
		}
	}
	return out
}

// tallies orders counts from the most, then by name.
func tallies(counts map[uuid.UUID]int, name func(uuid.UUID) string) []Tally {
	out := make([]Tally, 0, len(counts))
	for id, n := range counts {
		t := Tally{ID: id, Count: n}
		if id != uuid.Nil {
			t.Name = name(id)
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Tally) int {
		return cmp.Or(b.Count-a.Count, cmp.Compare(a.Name, b.Name), slices.Compare(a.ID[:], b.ID[:]))
	})
	return out
}
