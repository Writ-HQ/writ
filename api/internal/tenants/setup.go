package tenants

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
)

// This file is what setting a workspace up changes on the tenant (decision
// 0066): the sections it shows, its province and level of government, and
// the hook that applies a starter set while the tenant is created.

// Section is a sidebar section a workspace may choose to show. Overview,
// Contacts and Settings are always shown and are not listed. The values
// match the database's tenants_sections_known check, the Section enum in
// the API contract and the web app's sections, which a test pins.
type Section string

// The sections a workspace chooses from.
const (
	SectionMap         Section = "map"
	SectionCasework    Section = "casework"
	SectionTasks       Section = "tasks"
	SectionInbox       Section = "inbox"
	SectionReplies     Section = "replies"
	SectionPosts       Section = "posts"
	SectionEmail       Section = "email"
	SectionForms       Section = "forms"
	SectionEvents      Section = "events"
	SectionPetitions   Section = "petitions"
	SectionPayments    Section = "payments"
	SectionMemberships Section = "memberships"
	SectionShifts      Section = "shifts"
	SectionVolunteers  Section = "volunteers"
)

// Sections lists every section a workspace may choose, in the sidebar's
// order.
var Sections = []Section{
	SectionMap, SectionCasework, SectionTasks, SectionInbox, SectionReplies, SectionPosts, SectionEmail,
	SectionForms, SectionEvents, SectionPetitions, SectionPayments, SectionMemberships, SectionShifts, SectionVolunteers,
}

// Shows reports whether the tenant shows the section: every section when
// it never chose (made before setup existed), else the ones it chose.
// Showing is not permission: a hidden section's pages and data are still
// there for whoever may use them.
func (t Tenant) Shows(s Section) bool {
	return t.Sections == nil || slices.Contains(t.Sections, s)
}

// validSections checks a choice of sections and returns it in the order
// of Sections, without repeats.
func validSections(in []Section) ([]Section, error) {
	for _, s := range in {
		if !slices.Contains(Sections, s) {
			return nil, &InvalidError{Field: "sections", Message: fmt.Sprintf("sections: %q is not a section.", s)}
		}
	}
	out := make([]Section, 0, len(in))
	for _, s := range Sections {
		if slices.Contains(in, s) {
			out = append(out, s)
		}
	}
	return out, nil
}

func sectionStrings(in []Section) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = string(s)
	}
	return out
}

func sectionsFromRow(in []string) []Section {
	if in == nil {
		return nil
	}
	out := make([]Section, len(in))
	for i, s := range in {
		out[i] = Section(s)
	}
	return out
}

// provinceZones are Canada's provinces and territories, as two-letter
// codes, and the time zone a new workspace there starts with: that of its
// largest city. An owner changes it in Settings.
var provinceZones = map[string]string{
	"AB": "America/Edmonton", "BC": "America/Vancouver", "MB": "America/Winnipeg", "NB": "America/Halifax",
	"NL": "America/St_Johns", "NS": "America/Halifax", "NT": "America/Edmonton", "NU": "America/Toronto",
	"ON": "America/Toronto", "PE": "America/Halifax", "QC": "America/Toronto", "SK": "America/Regina",
	"YT": "America/Whitehorse",
}

// ZoneOfProvince is the time zone a new workspace in the province starts
// with, if it is one.
func ZoneOfProvince(province string) (string, bool) {
	zone, ok := provinceZones[province]
	return zone, ok
}

func validProvince(p string) error {
	if _, ok := provinceZones[p]; !ok {
		return &InvalidError{Field: "province", Message: "province must be a Canadian province or territory, as its two-letter code."}
	}
	return nil
}

// The levels of government an office or a campaign belongs to.
const (
	LevelFederal    = "federal"
	LevelProvincial = "provincial"
	LevelMunicipal  = "municipal"
)

func validGovernmentLevel(kind Kind, level string) error {
	switch {
	case level != LevelFederal && level != LevelProvincial && level != LevelMunicipal:
		return &InvalidError{Field: "government_level", Message: "government_level must be federal, provincial or municipal."}
	case kind != KindOffice && kind != KindCampaign:
		return &InvalidError{Field: "government_level", Message: "government_level is only for an office or a campaign."}
	}
	return nil
}

// Setup is a new workspace's answers: what it wants to do first (goals),
// the languages it works in, and the ids of the starter items left on.
// What they mean is the starter package's (SetupApplier).
type Setup struct {
	Goals     []string
	Languages []string
	Items     []string
}

// SetupApplier turns a Setup into a starting point. The tenants module
// does not know what the answers mean; package starter does.
type SetupApplier interface {
	// Plan checks the setup for a workspace of the kind and returns the
	// sections its goals choose. Bad answers are *InvalidError.
	Plan(kind Kind, s Setup) ([]Section, error)
	// Apply makes the starter items inside tx, the transaction that
	// creates the tenant, acting as it: if it fails, no workspace is made.
	Apply(ctx context.Context, tx pgx.Tx, user auth.User, t Tenant, s Setup) error
}

// WithSetup lets Create take a Setup.
func (s *Service) WithSetup(a SetupApplier) *Service {
	s.setup = a
	return s
}
