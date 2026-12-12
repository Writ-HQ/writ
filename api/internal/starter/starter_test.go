package starter

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var kinds = []tenants.Kind{tenants.KindOffice, tenants.KindCampaign, tenants.KindAdvocacy, tenants.KindCharity, tenants.KindBusiness}

func ids(items []Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

// The table, pinned: changing what a kind starts with is a decision, so it
// fails here first.
func TestStarterTable(t *testing.T) {
	all := []Goal{GoalRequests, GoalNewsletters, GoalSignups, GoalVolunteers}
	for kind, want := range map[tenants.Kind][]string{
		tenants.KindOffice: {"tag.newsletter", "tag.event", "tag.volunteer", "topic.immigration", "topic.housing", "topic.benefits",
			"topic.taxes", "topic.other", "form.newsletter", "template.newsletter", "template.volunteer_call"},
		tenants.KindCampaign: {"tag.volunteer", "tag.sign_request", "tag.donor", "tag.newsletter", "topic.question", "topic.event",
			"topic.other", "form.volunteer", "template.newsletter", "template.volunteer_call"},
		tenants.KindAdvocacy: {"tag.donor", "tag.volunteer", "tag.member", "tag.newsletter", "topic.question", "topic.services",
			"topic.other", "form.supporter", "template.newsletter", "template.volunteer_call"},
		tenants.KindCharity: {"tag.donor", "tag.volunteer", "tag.member", "tag.newsletter", "topic.question", "topic.services",
			"topic.other", "form.supporter", "template.newsletter", "template.volunteer_call"},
		tenants.KindBusiness: {"tag.customer", "tag.lead", "tag.newsletter", "tag.volunteer", "topic.question", "topic.complaint",
			"topic.other", "form.contact", "template.newsletter", "template.volunteer_call"},
	} {
		p, err := PreviewOf(kind, all, []string{"en", "fr"})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if got := ids(p.Items); !slices.Equal(got, want) {
			t.Errorf("%s: items %v\nwant %v", kind, got, want)
		}
	}
}

func TestOffered(t *testing.T) {
	for _, kind := range kinds {
		got := Offered(kind)
		if kind.Has(tenants.PackPayments) != slices.Contains(got, GoalPayments) {
			t.Errorf("%s: offered %v", kind, got)
		}
		if len(got) < len(Goals)-1 {
			t.Errorf("%s: offered only %v", kind, got)
		}
	}
}

func TestSections(t *testing.T) {
	p, err := PreviewOf(tenants.KindOffice, []Goal{GoalSocial, GoalRequests, GoalVolunteers}, []string{"en"})
	if err != nil {
		t.Fatal(err)
	}
	want := []tenants.Section{tenants.SectionMap, tenants.SectionCasework, tenants.SectionTasks, tenants.SectionInbox, tenants.SectionReplies,
		tenants.SectionPosts, tenants.SectionVolunteers}
	if !slices.Equal(p.Sections, want) {
		t.Errorf("an office's sections = %v, want %v (no shifts: not in its packs)", p.Sections, want)
	}
	p, err = PreviewOf(tenants.KindCharity, []Goal{GoalVolunteers, GoalPayments}, []string{"fr"})
	if err != nil {
		t.Fatal(err)
	}
	want = []tenants.Section{tenants.SectionPayments, tenants.SectionMemberships, tenants.SectionShifts, tenants.SectionVolunteers}
	if !slices.Equal(p.Sections, want) {
		t.Errorf("a charity's sections = %v, want %v", p.Sections, want)
	}
	// Collecting sign-ups shows Petitions only to the kinds with the pack.
	p, err = PreviewOf(tenants.KindCampaign, []Goal{GoalSignups}, []string{"en"})
	if err != nil || !slices.Equal(p.Sections, []tenants.Section{tenants.SectionForms, tenants.SectionEvents, tenants.SectionPetitions}) {
		t.Errorf("a campaign's sections = %v (%v), want forms, events and petitions", p.Sections, err)
	}
	p, err = PreviewOf(tenants.KindOffice, []Goal{GoalSignups}, []string{"en"})
	if err != nil || !slices.Equal(p.Sections, []tenants.Section{tenants.SectionForms, tenants.SectionEvents}) {
		t.Errorf("an office's sections = %v (%v), want forms and events", p.Sections, err)
	}
	p, err = PreviewOf(tenants.KindBusiness, nil, []string{"en"})
	if err != nil || len(p.Sections) != 0 || !slices.Equal(ids(p.Items), []string{"tag.customer", "tag.lead"}) || len(p.Goals) != len(Goals) {
		t.Errorf("no goals yet: %+v, %v", p, err)
	}
}

func TestEveryItemIsWritten(t *testing.T) {
	seen := map[string]Item{}
	for _, kind := range kinds {
		p, err := PreviewOf(kind, Offered(kind), []string{"en", "fr"})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range p.Items {
			if prev, ok := seen[it.ID]; ok && (prev.Name != it.Name || prev.Type != it.Type) {
				t.Errorf("%s means two things", it.ID)
			}
			seen[it.ID] = it
			if !strings.HasPrefix(it.ID, map[ItemType]string{TypeTag: "tag.", TypeTopic: "topic.", TypeForm: "form.", TypeTemplate: "template."}[it.Type]) {
				t.Errorf("%s: id does not say it is a %s", it.ID, it.Type)
			}
			texts := []Text{it.Name}
			switch it.Type {
			case TypeForm:
				texts = append(texts, it.Title, it.Intro, it.Thanks)
				for _, tag := range it.Tags {
					if !slices.Contains(ids(kindItems[kind]), tag) {
						t.Errorf("%s (%s) adds %s, which the kind does not always start with", it.ID, kind, tag)
					}
				}
			case TypeTemplate:
				texts = append(texts, it.Subject, it.Body)
			}
			for _, x := range texts {
				if x.EN == "" || x.FR == "" {
					t.Errorf("%s: a text is missing a language: %+v", it.ID, x)
				}
			}
		}
	}
}

func TestAnswersAreChecked(t *testing.T) {
	for name, c := range map[string]struct {
		kind  tenants.Kind
		setup tenants.Setup
		field string
	}{
		"no goals":            {tenants.KindOffice, tenants.Setup{Languages: []string{"en"}}, "setup.goals"},
		"an unknown goal":     {tenants.KindOffice, tenants.Setup{Goals: []string{"fundraising"}, Languages: []string{"en"}}, "setup.goals"},
		"payments for office": {tenants.KindOffice, tenants.Setup{Goals: []string{"payments"}, Languages: []string{"en"}}, "setup.goals"},
		"a goal twice":        {tenants.KindOffice, tenants.Setup{Goals: []string{"social", "social"}, Languages: []string{"en"}}, "setup.goals"},
		"no language":         {tenants.KindOffice, tenants.Setup{Goals: []string{"social"}}, "setup.languages"},
		"another language":    {tenants.KindOffice, tenants.Setup{Goals: []string{"social"}, Languages: []string{"de"}}, "setup.languages"},
		"a language twice":    {tenants.KindOffice, tenants.Setup{Goals: []string{"social"}, Languages: []string{"fr", "fr"}}, "setup.languages"},
		"an item not offered": {tenants.KindOffice, tenants.Setup{Goals: []string{"social"}, Languages: []string{"en"}, Items: []string{"topic.housing"}}, "setup.items"},
		"another kind's item": {tenants.KindOffice, tenants.Setup{Goals: []string{"requests"}, Languages: []string{"en"}, Items: []string{"tag.lead"}}, "setup.items"},
		"an item twice":       {tenants.KindOffice, tenants.Setup{Goals: []string{"requests"}, Languages: []string{"en"}, Items: []string{"tag.event", "tag.event"}}, "setup.items"},
		"an unknown kind":     {"club", tenants.Setup{Goals: []string{"social"}, Languages: []string{"en"}}, "kind"},
	} {
		_, err := Applier{}.Plan(c.kind, c.setup)
		var invalid *tenants.InvalidError
		if !errors.As(err, &invalid) || invalid.Field != c.field {
			t.Errorf("%s: %v, want a problem with %s", name, err, c.field)
		}
	}
	sections, err := Applier{}.Plan(tenants.KindOffice, tenants.Setup{Goals: []string{"newsletters"}, Languages: []string{"en"}, Items: []string{}})
	if err != nil || !slices.Equal(sections, []tenants.Section{tenants.SectionEmail}) {
		t.Errorf("nothing kept: %v, %v", sections, err)
	}
}

// The goals, item types and sections are the contract's, and the sections
// that need a pack are the web app's.
func TestMatchesTheContract(t *testing.T) {
	spec, err := os.ReadFile("../../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	enum := func(schema string) []string {
		m := regexp.MustCompile(`(?s)\n    ` + schema + `:\n.*?enum: \[([^\]]*)\]`).FindSubmatch(spec)
		if m == nil {
			t.Fatalf("no enum for %s", schema)
		}
		return strings.Split(strings.ReplaceAll(string(m[1]), " ", ""), ",")
	}
	var goals []string
	for _, g := range Goals {
		goals = append(goals, string(g))
	}
	if got := enum("SetupGoal"); !slices.Equal(got, goals) {
		t.Errorf("SetupGoal = %v, want %v", got, goals)
	}
	var sections []string
	for _, s := range tenants.Sections {
		sections = append(sections, string(s))
	}
	if got := enum("Section"); !slices.Equal(got, sections) {
		t.Errorf("Section = %v, want %v", got, sections)
	}
	web, err := os.ReadFile("../../../web/src/components/dashboard/sections.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range tenants.Sections {
		m := regexp.MustCompile(`(?s)key: "` + string(s) + `"[^}]*?(?:pack: "(\w+)"[^}]*)?}`).FindSubmatch(web)
		if m == nil {
			t.Errorf("the web app has no section %s", s)
			continue
		}
		if want := string(sectionPacks[s]); string(m[1]) != want {
			t.Errorf("section %s: the web app's pack is %q, here %q", s, m[1], want)
		}
	}
}
