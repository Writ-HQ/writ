package assist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ErrNoMail means this server cannot send the email approving would send
// (MAIL_FROM).
var ErrNoMail = errors.New("assist: this server cannot send email")

// ApproveInput is what the approver changes. Summary is a new case's
// summary (intake); Briefing are changes to a briefing.
type ApproveInput struct {
	Summary  string
	Briefing BriefingEdits
	Step     StepEdits
}

// ErrNothingToApprove means the suggestion proposes nothing Writ can do:
// not casework, or the assistant could not read the email.
var ErrNothingToApprove = errors.New("assist: the suggestion proposes nothing to do")

// ApplyError is a step of an approval that the module refused. Its
// message is safe to show; what was made before it stays.
type ApplyError struct{ Message string }

func (e *ApplyError) Error() string { return "assist: " + e.Message }

// Applied is what approving a suggestion did: for intake, the person and
// case it made or used.
type Applied struct {
	Suggestion Suggestion
	PersonID   uuid.UUID
	CaseID     uuid.UUID
	CaseNumber int64
}

// Approve does what a suggestion proposes, as the caller. For a briefing
// (decision 0097) it queues the email to the owners. For intake it adds
// the person if new, opens the case if new, and files the email on it;
// in.Summary, if not empty, replaces the drafted case summary.
//
// Each step runs through its own module, in that module's transaction,
// with the caller's permissions. The suggestion is taken first (approved,
// so no one else applies it at the same time); when a step fails, what
// was made is written into it and it waits again, so approving it again
// goes on from there.
func (s *Service) Approve(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in ApproveInput) (Applied, error) {
	summary := strings.TrimSpace(in.Summary)
	var (
		body     IntakeBody
		briefing bool
		caseStep bool
	)
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := assistdb.New(tx).GetSuggestionForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		d, ok := Lookup(Kind(row.Assistant))
		if !ok || !m.Role.Can(d.Read) {
			return ErrNotFound
		}
		if !m.Role.Can(d.Act) {
			return ErrForbidden
		}
		if d.Kind == CaseAgentKind {
			caseStep = true
			return nil
		}
		if d.Kind == Briefing {
			briefing = true
			return s.approveBriefing(ctx, tx, user, m, row, in.Briefing)
		}
		if d.Kind != Intake {
			return ErrNothingToApprove
		}
		if err := json.Unmarshal(row.Body, &body); err != nil {
			return fmt.Errorf("assist: reading an intake suggestion: %w", err)
		}
		if body.Outcome != OutcomeProposed || body.Casework == nil || !*body.Casework || body.Person == nil || body.Case == nil {
			return ErrNothingToApprove
		}
		_, err = decide(ctx, tx, s.now(), id, user.ID, "approved")
		return err
	})
	if err != nil {
		return Applied{}, err
	}
	if caseStep {
		return s.approveCaseStep(ctx, user, m, id, in.Step)
	}
	sug, err := s.suggestionOf(ctx, user, m, id)
	if err != nil || briefing {
		return Applied{Suggestion: sug}, err
	}
	emailID := sug.SubjectID

	out, applyErr := s.applyIntake(ctx, user, m, &body, summary, emailID)
	if applyErr != nil {
		// Keep what was made and let it wait again.
		err := database.WithTenant(context.WithoutCancel(ctx), s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
			return s.saveProgress(ctx, tx, id, body, true)
		})
		return Applied{}, errors.Join(applyErr, err)
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := s.saveProgress(ctx, tx, id, body, false); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "suggestion.approved", EntityType: "suggestion", EntityID: id,
			Metadata: map[string]any{"assistant": string(Intake), "case_id": out.CaseID, "case_email_id": emailID},
		})
	})
	if err != nil {
		return Applied{}, err
	}
	if out.Suggestion, err = s.suggestionOf(ctx, user, m, id); err != nil {
		return Applied{}, err
	}
	return out, nil
}

func (s *Service) suggestionOf(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Suggestion, error) {
	var out Suggestion
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := assistdb.New(tx).GetSuggestion(ctx, id)
		if err != nil {
			return err
		}
		out = fromRow(row, s.now())
		return nil
	})
	return out, err
}

// saveProgress writes the body back; reopen puts it back to waiting.
func (s *Service) saveProgress(ctx context.Context, tx pgx.Tx, id uuid.UUID, body IntakeBody, reopen bool) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	var person uuid.NullUUID
	if body.Person != nil && body.Person.ID != nil {
		person = uuid.NullUUID{UUID: *body.Person.ID, Valid: true}
	}
	q := assistdb.New(tx)
	if err := q.SetSuggestionBody(ctx, assistdb.SetSuggestionBodyParams{Body: b, PersonID: person, ID: id}); err != nil {
		return err
	}
	if reopen {
		return q.ReopenSuggestion(ctx, id)
	}
	return nil
}

// applyIntake makes the person and the case if they are new, and files
// the email. It changes body as it goes, so the caller can keep progress.
func (s *Service) applyIntake(ctx context.Context, user auth.User, m tenants.Membership, body *IntakeBody, summary string, emailID uuid.UUID) (Applied, error) {
	if s.intake.People == nil || s.intake.Cases == nil {
		return Applied{}, errors.New("assist: approving intake needs the contacts and cases services")
	}
	if body.Person.ID == nil {
		np := body.Person.New
		if np == nil {
			return Applied{}, ErrNothingToApprove
		}
		in := contacts.PersonInput{FirstName: np.FirstName, LastName: np.LastName, Language: contacts.Language(np.Language)}
		if np.Email != "" {
			in.Emails = []string{np.Email}
		}
		if np.Phone != "" {
			in.Phones = []contacts.PhoneInput{{Number: np.Phone}}
		}
		p, err := s.intake.People.CreatePerson(ctx, user, m, in)
		if err != nil {
			return Applied{}, applyFailure("adding the person", err)
		}
		id := p.ID
		body.Person = &IntakePerson{ID: &id, Name: strings.TrimSpace(p.FirstName + " " + p.LastName)}
	}
	personID := *body.Person.ID

	if body.Case.ID == nil {
		nc := body.Case.New
		if nc == nil {
			return Applied{}, ErrNothingToApprove
		}
		in := cases.CaseInput{PersonID: personID, Summary: nc.Summary, Agency: nc.Agency}
		if summary != "" {
			in.Summary = summary
		}
		if nc.TopicID != nil {
			in.TopicID = *nc.TopicID
		}
		if nc.DueOn != nil {
			if due, err := time.Parse(time.DateOnly, *nc.DueOn); err == nil {
				in.DueOn = &due
			}
		}
		c, err := s.intake.Cases.CreateCase(ctx, user, m, in)
		if err != nil {
			return Applied{}, applyFailure("opening the case", err)
		}
		id := c.ID
		body.Case = &IntakeCase{ID: &id, Number: c.Number, Summary: c.Summary}
	}

	if _, err := s.intake.Cases.FileEmail(ctx, user, m, emailID, body.Case.Number); err != nil {
		return Applied{}, applyFailure("filing the email", err)
	}
	return Applied{PersonID: personID, CaseID: *body.Case.ID, CaseNumber: body.Case.Number}, nil
}

// applyFailure turns a module's refusal into something the caller can
// show; anything else stays an error.
func applyFailure(step string, err error) error {
	var (
		people *contacts.InvalidError
		cs     *cases.InvalidError
	)
	switch {
	case errors.As(err, &people):
		return &ApplyError{Message: step + ": " + people.Message}
	case errors.As(err, &cs):
		return &ApplyError{Message: step + ": " + cs.Message}
	case errors.Is(err, contacts.ErrForbidden), errors.Is(err, cases.ErrForbidden):
		return ErrForbidden
	case errors.Is(err, cases.ErrAlreadyFiled):
		return ErrNotPending
	case errors.Is(err, contacts.ErrNotFound), errors.Is(err, cases.ErrNotFound):
		return &ApplyError{Message: step + ": what the suggestion names is gone."}
	}
	return fmt.Errorf("assist: %s: %w", step, err)
}
