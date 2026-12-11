package petitions

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/petitions/petitionsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the public side: a petition's page, signing it, and
// following the link. No one is signed in. Each request finds the tenant
// from the key or token alone, through a database function (migration
// 00076), and then works inside that tenant as Writ itself
// (database.WithSystem).

// Organisation is who is asking, as the page must say.
type Organisation struct {
	Name          string
	PostalAddress string
	Email         string
}

// PublicPetition is what a petition's page shows. It never names anyone
// who signed.
type PublicPetition struct {
	Key string
	Text
	Goal *int
	// Signatures is how many have signed, or nil when the petition does
	// not show it.
	Signatures    *int
	AskPostalCode bool
	AskComment    bool
	ClosesAt      *time.Time
	Organisation  Organisation
}

// Request is what someone typed into a petition's page.
type Request struct {
	FirstName, LastName, Email string
	// Language is the page's, "en" or "fr".
	Language string
	// PostalCode and Comment are kept only when the petition asks for
	// them; a postal code is then required, a comment is not.
	PostalCode, Comment string
	// KeepInformed is the box agreeing to get the workspace's email.
	KeepInformed bool
	// Website is a field people do not see; programs filling in pages
	// do, and their request is dropped.
	Website string
}

// Confirmation is what a confirmation link's page shows. It never says
// who the person is.
type Confirmation struct {
	OrganisationName string
	Title            string
	Language         string
	Confirmed        bool
	// AlreadySigned means the person had signed before, and this
	// signature was not counted again.
	AlreadySigned bool
}

// Public returns an open petition by its key.
func (s *Service) Public(ctx context.Context, key string) (PublicPetition, error) {
	var out PublicPetition
	err := s.inPetition(ctx, key, func(p page) error {
		row, settings := p.petition, p.settings
		out = PublicPetition{
			Key: key, Text: Text{TitleEN: row.TitleEn, TitleFR: row.TitleFr, StatementEN: row.StatementEn, StatementFR: row.StatementFr,
				AddressedTo: row.AddressedTo},
			AskPostalCode: row.AskPostalCode, AskComment: row.AskComment, ClosesAt: row.ClosesAt,
			Organisation: Organisation{Name: settings.FromName, PostalAddress: settings.PostalAddress, Email: settings.ReplyTo},
		}
		if row.Goal.Valid {
			out.Goal = new(int(row.Goal.Int32))
		}
		if row.ShowCount {
			out.Signatures = new(int(row.Signatures))
		}
		return nil
	})
	return out, wrap("reading a public petition", err)
}

// Sign signs a petition: the signature waits 7 days for the link sent to
// the address to be followed. It says nothing about whether the address
// is known or has signed. A second signature from the same address within
// a day sends nothing more, so a page cannot be used to flood someone's
// inbox.
func (s *Service) Sign(ctx context.Context, key string, r Request) error {
	if !s.mailOn {
		return ErrMailOff
	}
	if r.Language != "en" && r.Language != "fr" {
		return invalid("language", "language must be en or fr.")
	}
	person, err := contacts.CheckSignup(r.FirstName, r.LastName, r.Email, "", contacts.Language(r.Language))
	if err != nil {
		return wrapContacts("checking a signature", err)
	}
	first, last := person.Names()
	if last == "" {
		return &InvalidError{Field: "last_name", Required: true, Message: "last_name is required."}
	}
	email := person.Emails()[0]
	err = s.inPetition(ctx, key, func(p page) error {
		row := p.petition
		var postal, comment *string
		if row.AskPostalCode {
			code, err := PostalCode(r.PostalCode)
			if err != nil {
				return err
			}
			postal = &code
		}
		if row.AskComment {
			c, err := validComment(r.Comment)
			if err != nil {
				return err
			}
			comment = c
		}
		if r.Website != "" {
			return nil
		}
		q := petitionsdb.New(p.tx)
		asked, err := q.RecentlySigned(ctx, petitionsdb.RecentlySignedParams{PetitionID: row.ID, Email: email})
		if err != nil || asked {
			return err
		}
		id, err := q.CreatePending(ctx, petitionsdb.CreatePendingParams{
			PetitionID: row.ID, Language: r.Language, FirstName: &first, LastName: &last, Email: &email, PostalCode: postal,
			Comment: comment, KeepInformed: r.KeepInformed,
		})
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, p.tx, LinkArgs{TenantID: p.tenantID, SignatureID: id}, nil)
		return err
	})
	return wrap("signing a petition", err)
}

// canadianPostalCode is a Canadian postal code without its space.
var canadianPostalCode = regexp.MustCompile(`^[A-Z][0-9][A-Z][0-9][A-Z][0-9]$`)

// PostalCode checks a postal code as typed: in capitals, with single
// spaces; a Canadian one is written A1A 1A1. Codes from elsewhere are
// kept as typed, if they look like one: 3 to 10 letters, digits, spaces
// and hyphens.
func PostalCode(typed string) (string, error) {
	code := strings.Join(strings.Fields(strings.ToUpper(typed)), " ")
	if code == "" {
		return "", &InvalidError{Field: "postal_code", Required: true, Message: "postal_code is required."}
	}
	if joined := strings.ReplaceAll(code, " ", ""); canadianPostalCode.MatchString(joined) {
		return joined[:3] + " " + joined[3:], nil
	}
	ok := len(code) >= 3 && len(code) <= 10
	for i, c := range code {
		letterOrDigit := c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		inner := i > 0 && i < len(code)-1 && (c == ' ' || c == '-')
		if !letterOrDigit && !inner {
			ok = false
		}
	}
	if !ok {
		return "", invalid("postal_code", "postal_code is not a postal code.")
	}
	return code, nil
}

// validComment trims a comment; an empty one is none.
func validComment(typed string) (*string, error) {
	c := strings.TrimSpace(typed)
	if c == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(c) > MaxCommentRunes || !utf8.ValidString(c) ||
		strings.ContainsFunc(c, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
		return nil, invalid("comment", "comment must be at most %d characters.", MaxCommentRunes)
	}
	return &c, nil
}

// workspace is what a public page needs of the workspace it belongs to:
// its mail settings, which say who is asking.
type workspace struct {
	settings messaging.Settings
}

// publicWorkspace returns the workspace tx works in, if it has the
// petitions pack and its mail settings; otherwise ErrNotFound, as for a
// key or a token that does not exist.
func publicWorkspace(ctx context.Context, tx pgx.Tx) (workspace, error) {
	kind, err := tenants.KindOf(ctx, tx)
	if err != nil {
		return workspace{}, err
	}
	if !kind.Has(tenants.PackPetitions) {
		return workspace{}, ErrNotFound
	}
	settings, err := messaging.SettingsFor(ctx, tx)
	if err != nil {
		return workspace{}, err
	}
	if settings == nil {
		return workspace{}, ErrNotFound
	}
	return workspace{settings: *settings}, nil
}

// page is an open petition found by its page's key, inside its tenant.
type page struct {
	workspace
	tx       pgx.Tx
	tenantID uuid.UUID
	petition petitionsdb.GetPetitionRow
}

// inPetition finds an open petition by key, in a workspace publicWorkspace
// allows, and runs fn inside its tenant.
func (s *Service) inPetition(ctx context.Context, key string, fn func(page) error) error {
	var found petitionsdb.FindPublicPetitionRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = petitionsdb.New(tx).FindPublicPetition(ctx, key)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return err
	}
	return database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		w, err := publicWorkspace(ctx, tx)
		if err != nil {
			return err
		}
		row, err := petitionsdb.New(tx).GetPetition(ctx, found.PetitionID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if statusOf(row.Status, row.ClosesAt, s.now()) != Open {
			return ErrNotFound
		}
		return fn(page{workspace: w, tx: tx, tenantID: found.TenantID, petition: row})
	})
}

// LookUpConfirmation says what a confirmation link is for, without
// changing anything. A link unknown, run out, or whose petition is no
// longer open is ErrNotFound, unless it was confirmed.
func (s *Service) LookUpConfirmation(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, false)
}

// Confirm follows a confirmation link: the person is found by address or
// added, their signature counts, and they get the petition's tags. Their
// consent to email is recorded only if they ticked keep_informed.
// Following it again changes nothing.
func (s *Service) Confirm(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, true)
}

func (s *Service) confirm(ctx context.Context, token string, apply bool) (Confirmation, error) {
	hash := linktoken.Hash(token)
	if hash == nil {
		return Confirmation{}, ErrNotFound
	}
	var found petitionsdb.FindSignatureByTokenRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = petitionsdb.New(tx).FindSignatureByToken(ctx, hash)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return Confirmation{}, wrap("finding a confirmation link", err)
	}
	var out Confirmation
	err = database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		sig, err := q.GetAnySignatureForUpdate(ctx, found.SignatureID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		w, err := publicWorkspace(ctx, tx)
		if err != nil {
			return err
		}
		petition, err := q.GetAnyPetition(ctx, sig.PetitionID)
		if err != nil {
			return err
		}
		// A signature waiting to be confirmed can no longer be once its
		// time has run out, or its petition is deleted or not open.
		waiting := sig.Status == "pending"
		if waiting && (!sig.ExpiresAt.After(s.now()) || petition.DeletedAt != nil ||
			statusOf(petition.Status, petition.ClosesAt, s.now()) != Open) {
			return ErrNotFound
		}
		out = Confirmation{
			OrganisationName: w.settings.FromName, Title: title(petition.TitleEn, petition.TitleFr, sig.Language), Language: sig.Language,
			Confirmed: !waiting, AlreadySigned: sig.Status == "duplicate",
		}
		if !apply || !waiting {
			return nil
		}
		person, err := contacts.CheckSignup(deref(sig.FirstName), deref(sig.LastName), deref(sig.Email), "", contacts.Language(sig.Language))
		if err != nil {
			return wrapContacts("checking a signature", err)
		}
		personID, added, err := contacts.AddFromSignup(ctx, tx, contacts.Signup{
			Person: person, Note: "Petition: " + title(petition.TitleEn, petition.TitleFr, "en"), TagIDs: petition.TagIds, At: s.now(),
			WithoutConsent: !sig.KeepInformed, Source: contacts.SourcePetition,
		})
		if err != nil {
			return err
		}
		signed, err := q.HasSigned(ctx, petitionsdb.HasSignedParams{PetitionID: petition.ID, PersonID: someone(personID)})
		if err != nil {
			return err
		}
		status := "confirmed"
		if signed {
			status = "duplicate"
		}
		if err := q.ConfirmPending(ctx, petitionsdb.ConfirmPendingParams{ID: sig.ID, Status: status, PersonID: someone(personID)}); err != nil {
			return err
		}
		out.Confirmed, out.AlreadySigned = true, signed
		if added {
			if err := events.Publish(ctx, s.events, tx, events.About(events.PersonCreated, personID)); err != nil {
				return err
			}
		}
		if !signed {
			if err := events.Publish(ctx, s.events, tx, events.Event{
				Type: events.PetitionSigned, PersonID: personID, Data: map[string]string{"petition_id": petition.ID.String()},
			}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: found.TenantID, Action: "petition_signature.confirmed", EntityType: "petition_signature", EntityID: sig.ID,
			Metadata: map[string]any{"petition_id": petition.ID, "person_id": personID, "added": added, "keep_informed": sig.KeepInformed,
				"already_signed": signed},
		})
	})
	return out, wrap("confirming a signature", err)
}

func wrapContacts(doing string, err error) error {
	var inv *contacts.InvalidError
	if errors.As(err, &inv) {
		return &InvalidError{Field: inv.Field, Required: inv.Required, Message: inv.Message}
	}
	return wrap(doing, err)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
