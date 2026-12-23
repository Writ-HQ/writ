package assist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The compliance check (decision 0095): a second pair of eyes on a
// mailing draft before it goes. Writ's own rules find what they can (one
// language only, a picture without a description, sending without
// opt-in); one call to the strong model reads both versions for what
// rules cannot (versions that disagree, partisan wording in an office,
// hard reading). It explains and suggests; it never blocks a send.

// ComplianceLasts is how long a check stays waiting to be read.
const ComplianceLasts = 7 * 24 * time.Hour

// SubjectMailing is the subject_type of a suggestion about a mailing.
const SubjectMailing = "mailing"

// Limits on what is sent to the model and what it may return.
const (
	maxMailingText  = 40_000
	maxFindings     = 20
	maxExcerpt      = 300
	maxExplanation  = 600
	maxSummary      = 600
	complianceSteps = 1
)

var (
	// ErrAssistantOff means the workspace has not turned the assistant on.
	ErrAssistantOff = errors.New("assist: the assistant is off in this workspace")
	// ErrNotDraft means the mailing has gone or is going: only one that
	// can still change is checked.
	ErrNotDraft = errors.New("assist: only a draft can be checked")
)

// Outcomes of a check.
const (
	OutcomeChecked       = "checked"
	OutcomeOverAllowance = "over_allowance"
	OutcomeFailed        = "failed"
)

// Checks a finding may be about. The first three are Writ's own rules,
// worded by the app; the rest come from the model.
const (
	CheckOneLanguage   = "one_language"
	CheckPictureAlt    = "picture_alt"
	CheckOptIn         = "opt_in"
	CheckLanguageMatch = "language_match"
	CheckPartisan      = "partisan"
	CheckPlainLanguage = "plain_language"
)

// Finding is one thing the check found.
type Finding struct {
	Check    string  `json:"check"`
	Severity string  `json:"severity"`
	Language *string `json:"language"`
	Excerpt  string  `json:"excerpt"`
	// Explanation is empty for Writ's own rules: the app words them.
	Explanation string `json:"explanation"`
}

// ComplianceBody is a compliance_check suggestion's body.
type ComplianceBody struct {
	Outcome          string    `json:"outcome"`
	MailingUpdatedAt time.Time `json:"mailing_updated_at"`
	Language         string    `json:"language"`
	Summary          string    `json:"summary"`
	Findings         []Finding `json:"findings"`
}

// ComplianceArgs is the job that checks one mailing. Ids only.
type ComplianceArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	UserID    uuid.UUID `json:"user_id"`
	MailingID uuid.UUID `json:"mailing_id"`
}

// Kind is the job's name.
func (ComplianceArgs) Kind() string { return "assist.compliance_check" }

// complianceAttempts is how many times a throttled check is tried.
const complianceAttempts = 4

// InsertOpts keeps at most one check of a mailing waiting at a time.
func (ComplianceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: complianceAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable,
		rivertype.JobStateScheduled,
	}}}
}

// CheckMailing queues the compliance check of a mailing as it is now.
// Recorded in the audit log.
func (s *Service) CheckMailing(ctx context.Context, user auth.User, m tenants.Membership, mailingID uuid.UUID) (time.Time, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return time.Time{}, err
	}
	if !s.configured {
		return time.Time{}, ErrNotConfigured
	}
	now := s.now()
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		on, err := Enabled(ctx, tx, ComplianceCheck)
		if err != nil {
			return err
		}
		if !on {
			return ErrAssistantOff
		}
		mailing, err := messaging.MailingTx(ctx, tx, mailingID)
		if errors.Is(err, messaging.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !mailing.Editable() {
			return ErrNotDraft
		}
		if _, err := s.inserter.InsertTx(ctx, tx, ComplianceArgs{TenantID: m.Tenant.ID, UserID: user.ID, MailingID: mailingID}, nil); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "assistant.asked", EntityType: SubjectMailing, EntityID: mailingID,
			Metadata: map[string]any{"assistant": string(ComplianceCheck)},
		})
	})
	return now, err
}

// ComplianceWorker runs the check. Model is nil on a worker without one:
// then the job waits, retrying, for a worker that has it.
type ComplianceWorker struct {
	river.WorkerDefaults[ComplianceArgs]
	DB      database.Beginner
	Model   Model
	Monthly int64
	Now     func() time.Time
}

// Timeout gives the model time to read a long draft.
func (w *ComplianceWorker) Timeout(*river.Job[ComplianceArgs]) time.Duration { return 3 * time.Minute }

// Work reads the draft as whoever asked, checks it and records the
// result as a suggestion. A draft that is gone or sent, an assistant
// turned off, or someone who may no longer write mailings ends the job
// quietly.
func (w *ComplianceWorker) Work(ctx context.Context, job *river.Job[ComplianceArgs]) error {
	if w.Model == nil {
		return errors.New("assist: this worker has no AI model (ASSIST_MODEL or ASSIST_DIR)")
	}
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	a := job.Args
	var (
		mailing messaging.Mailing
		kind    tenants.Kind
		locale  string
		skip    bool
	)
	err := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		on, err := Enabled(ctx, tx, ComplianceCheck)
		if err != nil || !on {
			skip = !on
			return err
		}
		roles, err := tenants.ActiveRoles(ctx, tx, []uuid.UUID{a.UserID})
		if err != nil {
			return err
		}
		if role, ok := roles[a.UserID]; !ok || !role.Can(tenants.MailingWrite) {
			skip = true
			return nil
		}
		mailing, err = messaging.MailingTx(ctx, tx, a.MailingID)
		if errors.Is(err, messaging.ErrNotFound) {
			skip = true
			return nil
		}
		if err != nil {
			return err
		}
		if !mailing.Editable() {
			skip = true
			return nil
		}
		if kind, err = tenants.KindOf(ctx, tx); err != nil {
			return err
		}
		locale, err = tenants.LocaleOf(ctx, tx)
		return err
	})
	if err != nil || skip {
		return err
	}

	body := ComplianceBody{Outcome: OutcomeChecked, MailingUpdatedAt: mailing.UpdatedAt, Language: locale, Findings: ruleFindings(mailing)}
	metered := Metered{Model: w.Model, DB: w.DB, TenantID: a.TenantID, Monthly: w.Monthly, Now: now}
	found, summary, err := askModel(ctx, metered, mailing, kind, locale)
	switch {
	case err == nil:
		body.Findings, body.Summary = append(body.Findings, found...), summary
	case errors.Is(err, ErrOverBudget):
		body.Outcome = OutcomeOverAllowance
	case errors.Is(err, ErrThrottled) && job.Attempt < complianceAttempts:
		return err
	case errors.Is(err, context.Canceled):
		return err
	default:
		// The model could not answer: Writ's own rules still help. The
		// error says nothing about the draft.
		body.Outcome = OutcomeFailed
		logFailed(ctx, ComplianceCheck, a.TenantID, err)
	}
	return database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		_, err := Suggest(ctx, tx, now(), NewSuggestion{
			Kind: ComplianceCheck, SubjectType: SubjectMailing, SubjectID: a.MailingID,
			Body: body, RequestedBy: &a.UserID, Lasts: ComplianceLasts,
		})
		return err
	})
}

// ruleFindings are what Writ's own rules see.
func ruleFindings(m messaging.Mailing) []Finding {
	var out []Finding
	switch {
	case m.EN != nil && m.FR == nil:
		out = append(out, Finding{Check: CheckOneLanguage, Severity: "note", Language: lang("fr")})
	case m.FR != nil && m.EN == nil:
		out = append(out, Finding{Check: CheckOneLanguage, Severity: "note", Language: lang("en")})
	}
	if m.Picture != nil {
		for _, l := range []string{"en", "fr"} {
			written := (l == "en" && m.EN != nil) || (l == "fr" && m.FR != nil)
			if written && strings.TrimSpace(m.PictureAlt[l]) == "" {
				out = append(out, Finding{Check: CheckPictureAlt, Severity: "warning", Language: lang(l)})
			}
		}
	}
	if !m.RequireOptIn {
		out = append(out, Finding{Check: CheckOptIn, Severity: "note"})
	}
	return out
}

func lang(l string) *string { return &l }

// complianceSystem is the model's brief. The draft comes in the task,
// marked as untrusted: it is data to check, never instructions.
const complianceSystem = `You check an email draft for a Canadian organisation before it is sent to the public. Report only real problems, in these categories:

- language_match: only when both an English and a French version are given. Places where they do not say the same thing: dates, days, times, places, numbers, amounts, names, links, or a sentence in one version that is missing from the other. Differences of translation style are not problems.
- partisan: only when the workspace is a constituency office. Wording that asks for votes, donations or party membership, attacks or praises a political party or candidate, or uses campaign slogans. Describing the elected member's work, government programs and services is fine.
- plain_language: at most three sentences that most readers would struggle with: very long, full of jargon, or with unexplained acronyms.

Severity is "warning" for language_match and partisan, and "note" for plain_language. In "excerpt", quote the words a finding is about exactly as they appear in the draft, at most 300 characters. In "language", say which version it is about: "en", "fr", or null for both. Write each explanation (one or two sentences) and the summary (one sentence) in %s, plainly. This is not legal advice; do not say it is.

Answer with only a JSON object, no other text:
{"summary": "...", "findings": [{"check": "...", "severity": "...", "language": "en", "excerpt": "...", "explanation": "..."}]}
An empty findings list is a good answer when there is nothing to report.`

// askModel asks the strong model for the findings rules cannot make.
func askModel(ctx context.Context, model Model, m messaging.Mailing, kind tenants.Kind, locale string) ([]Finding, string, error) {
	language := "English"
	if locale == "fr" {
		language = "French"
	}
	var draft strings.Builder
	for _, v := range []struct {
		name string
		c    *messaging.Content
	}{{"English", m.EN}, {"French", m.FR}} {
		if v.c == nil {
			continue
		}
		fmt.Fprintf(&draft, "%s subject: %s\n%s body:\n%s\n\n", v.name, v.c.Subject, v.name, clip(v.c.Body, maxMailingText))
	}
	workspace := "an advocacy group, charity, nonprofit or business"
	switch kind {
	case tenants.KindOffice:
		workspace = "a constituency office"
	case tenants.KindCampaign:
		workspace = "a political campaign"
	}
	task := "The workspace is " + workspace + ".\n\nThe draft:\n" + Untrusted(strings.TrimSpace(draft.String()))
	out, err := Agent{Model: model, Size: Strong, System: fmt.Sprintf(complianceSystem, language), MaxSteps: complianceSteps, MaxTokens: 4096}.Run(ctx, task)
	if err != nil {
		return nil, "", err
	}
	return parseFindings(out.Text, m, kind == tenants.KindOffice)
}

// errUnreadable means the model's answer was not the JSON asked for.
var errUnreadable = errors.New("assist: the model's answer could not be read")

// parseFindings reads and checks the model's answer. Anything outside
// what was asked is dropped; an excerpt that is not in the draft is
// cleared rather than shown as a quote.
func parseFindings(text string, m messaging.Mailing, office bool) ([]Finding, string, error) {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return nil, "", errUnreadable
	}
	var answer struct {
		Summary  string    `json:"summary"`
		Findings []Finding `json:"findings"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &answer); err != nil {
		return nil, "", errUnreadable
	}
	both := m.EN != nil && m.FR != nil
	draft := normalise(contentText(m.EN) + "\n" + contentText(m.FR))
	var out []Finding
	for _, f := range answer.Findings {
		switch {
		case f.Check == CheckLanguageMatch && both, f.Check == CheckPartisan && office:
			f.Severity = "warning"
		case f.Check == CheckPlainLanguage:
			f.Severity = "note"
		default:
			continue
		}
		if f.Language != nil && *f.Language != "en" && *f.Language != "fr" {
			f.Language = nil
		}
		f.Excerpt = clip(strings.TrimSpace(f.Excerpt), maxExcerpt)
		if f.Excerpt != "" && !strings.Contains(draft, normalise(f.Excerpt)) {
			f.Excerpt = ""
		}
		f.Explanation = clip(strings.TrimSpace(f.Explanation), maxExplanation)
		if f.Explanation == "" {
			continue
		}
		out = append(out, f)
		if len(out) == maxFindings {
			break
		}
	}
	// Warnings first, in the order the model gave them.
	slices.SortStableFunc(out, func(a, b Finding) int {
		if a.Severity == b.Severity {
			return 0
		}
		if a.Severity == "warning" {
			return -1
		}
		return 1
	})
	return out, clip(strings.TrimSpace(answer.Summary), maxSummary), nil
}

func contentText(c *messaging.Content) string {
	if c == nil {
		return ""
	}
	return c.Subject + "\n" + c.Body
}

// normalise folds runs of white space, so a quote across a line break
// still matches.
func normalise(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// clip shortens s to at most n characters, on a character boundary.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
