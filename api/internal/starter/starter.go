// Package starter sets a new workspace up (decision 0066): from the kind,
// what it wants to do first (goals) and the languages it works in, it
// works out the sidebar sections it shows and the items it starts with
// (tags, case topics, a signup form, email templates), and makes those
// the owner kept while the workspace is created. Each item is made by the
// module that owns it, in the transaction that creates the workspace.
// After that, the items are the workspace's like anything it made itself.
package starter

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/forms"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Offered returns the goals a workspace of the kind is offered: every goal
// except those needing a pack the kind does not have.
func Offered(kind tenants.Kind) []Goal {
	out := make([]Goal, 0, len(Goals))
	for _, g := range Goals {
		if p, ok := goalPacks[g]; !ok || kind.Has(p) {
			out = append(out, g)
		}
	}
	return out
}

// Preview is what a setup would make.
type Preview struct {
	// Goals are those the kind is offered (Offered).
	Goals []Goal
	// Sections are those the goals show, within the kind's packs.
	Sections []tenants.Section
	// Items are what the kind and goals start with, tags first.
	Items []Item
}

func invalid(field, message string) error {
	return &tenants.InvalidError{Field: field, Message: message}
}

// checkAnswers checks the kind, the goals and the languages. allowNoGoals
// lets a preview be asked before the goals are chosen, for the goals
// offered.
func checkAnswers(kind tenants.Kind, goals []Goal, languages []string, allowNoGoals bool) error {
	if _, ok := kindItems[kind]; !ok {
		return invalid("kind", "kind is not a kind of workspace.")
	}
	offered := Offered(kind)
	if len(goals) == 0 && !allowNoGoals {
		return &tenants.InvalidError{Field: "setup.goals", Required: true, Message: "Choose at least one goal."}
	}
	for i, g := range goals {
		if !slices.Contains(offered, g) {
			return invalid("setup.goals", fmt.Sprintf("%q is not a goal offered to this kind of workspace.", g))
		}
		if slices.Contains(goals[:i], g) {
			return invalid("setup.goals", fmt.Sprintf("%q is there twice.", g))
		}
	}
	if len(languages) == 0 || len(languages) > 2 {
		return &tenants.InvalidError{Field: "setup.languages", Required: len(languages) == 0, Message: "Choose English, French or both."}
	}
	for i, l := range languages {
		if l != "en" && l != "fr" {
			return invalid("setup.languages", "Each language must be en or fr.")
		}
		if slices.Contains(languages[:i], l) {
			return invalid("setup.languages", fmt.Sprintf("%q is there twice.", l))
		}
	}
	return nil
}

// PreviewOf returns what a workspace of the kind with the goals starts
// with. With no goals it gives only the goals offered and the kind's own
// items.
func PreviewOf(kind tenants.Kind, goals []Goal, languages []string) (Preview, error) {
	if err := checkAnswers(kind, goals, languages, true); err != nil {
		return Preview{}, err
	}
	var sections []tenants.Section
	for _, s := range tenants.Sections {
		for _, g := range goals {
			p, needsPack := sectionPacks[s]
			if slices.Contains(goalSections[g], s) && (!needsPack || kind.Has(p)) && !slices.Contains(sections, s) {
				sections = append(sections, s)
			}
		}
	}
	all := slices.Clone(kindItems[kind])
	for _, g := range goals {
		all = append(all, goalItems[kind][g]...)
	}
	items := make([]Item, 0, len(all))
	for _, t := range typeOrder {
		for _, it := range all {
			if it.Type == t && !slices.ContainsFunc(items, func(x Item) bool { return x.ID == it.ID }) {
				items = append(items, it)
			}
		}
	}
	if sections == nil {
		sections = []tenants.Section{}
	}
	return Preview{Goals: Offered(kind), Sections: sections, Items: items}, nil
}

func goalsOf(in []string) []Goal {
	out := make([]Goal, len(in))
	for i, g := range in {
		out[i] = Goal(g)
	}
	return out
}

// Applier is the tenants.SetupApplier: it plans and applies setups.
type Applier struct{}

var _ tenants.SetupApplier = Applier{}

// chosen checks a setup and returns its preview and the items it keeps.
func chosen(kind tenants.Kind, s tenants.Setup) (Preview, []Item, error) {
	goals := goalsOf(s.Goals)
	if err := checkAnswers(kind, goals, s.Languages, false); err != nil {
		return Preview{}, nil, err
	}
	p, err := PreviewOf(kind, goals, s.Languages)
	if err != nil {
		return Preview{}, nil, err
	}
	var keep []Item
	for i, id := range s.Items {
		at := slices.IndexFunc(p.Items, func(it Item) bool { return it.ID == id })
		if at < 0 {
			return Preview{}, nil, invalid("setup.items", fmt.Sprintf("%q is not offered for these answers.", id))
		}
		if slices.Contains(s.Items[:i], id) {
			return Preview{}, nil, invalid("setup.items", fmt.Sprintf("%q is there twice.", id))
		}
	}
	for _, it := range p.Items {
		if slices.Contains(s.Items, it.ID) {
			keep = append(keep, it)
		}
	}
	return p, keep, nil
}

// Plan checks the setup and returns the sections its goals show.
func (Applier) Plan(kind tenants.Kind, s tenants.Setup) ([]tenants.Section, error) {
	p, _, err := chosen(kind, s)
	return p.Sections, err
}

// Apply makes the items the setup keeps, in t, inside tx, the transaction
// that creates it, and records the setup in its audit log: the goals and
// the item ids, which are Writ's words, not personal data.
func (Applier) Apply(ctx context.Context, tx pgx.Tx, user auth.User, t tenants.Tenant, s tenants.Setup) error {
	_, keep, err := chosen(t.Kind, s)
	if err != nil {
		return err
	}
	inLanguage := func(x Text) string {
		if t.DefaultLocale == "fr" {
			return x.FR
		}
		return x.EN
	}
	tags := map[string]uuid.UUID{}
	for _, it := range keep {
		switch it.Type {
		case TypeTag:
			id, err := contacts.CreateTagTx(ctx, tx, inLanguage(it.Name))
			if err != nil {
				return fmt.Errorf("starter: %s: %w", it.ID, err)
			}
			tags[it.ID] = id
		case TypeTopic:
			if _, err := cases.CreateTopicTx(ctx, tx, inLanguage(it.Name)); err != nil {
				return fmt.Errorf("starter: %s: %w", it.ID, err)
			}
		case TypeForm:
			d := forms.Draft{
				Name: inLanguage(it.Name),
				EN:   forms.Content{Title: it.Title.EN, Intro: it.Intro.EN, Thanks: it.Thanks.EN},
				FR:   forms.Content{Title: it.Title.FR, Intro: it.Intro.FR, Thanks: it.Thanks.FR},
			}
			for _, tagID := range it.Tags {
				if id, ok := tags[tagID]; ok {
					d.TagIDs = append(d.TagIDs, id)
				}
			}
			if _, err := forms.CreateTx(ctx, tx, user.ID, t.ID, d); err != nil {
				return fmt.Errorf("starter: %s: %w", it.ID, err)
			}
		case TypeTemplate:
			var en, fr *messaging.Content
			if slices.Contains(s.Languages, "en") {
				en = &messaging.Content{Subject: it.Subject.EN, Body: it.Body.EN}
			}
			if slices.Contains(s.Languages, "fr") {
				fr = &messaging.Content{Subject: it.Subject.FR, Body: it.Body.FR}
			}
			if _, err := messaging.CreateTemplateTx(ctx, tx, user.ID, inLanguage(it.Name), en, fr); err != nil {
				return fmt.Errorf("starter: %s: %w", it.ID, err)
			}
		}
	}
	ids := make([]string, len(keep))
	for i, it := range keep {
		ids[i] = it.ID
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: t.ID, ActorUserID: user.ID, Action: "tenant.setup_applied", EntityType: "tenant", EntityID: t.ID,
		Metadata: map[string]any{"goals": s.Goals, "languages": s.Languages, "items": ids},
	})
}
