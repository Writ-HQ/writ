package messaging

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Email during a trial (decision 0067). Nobody checks who a workspace is
// before it starts sending, so while it is on its trial:
//
//   - its first mailing to more than ReviewThreshold people waits for a
//     platform administrator's review, who sees who it is from, its text
//     and its audience's size, never who is in it;
//   - it sends at most DailyTrialLimit emails a day, on its own clock.
//
// A workspace that pays, or is comped, has neither limit.
const (
	ReviewThreshold = 500
	DailyTrialLimit = 200
	// MaxReviewNote is the longest note a reviewer may give when refusing.
	MaxReviewNote = 500
)

// needsReview says whether a mailing to count people must wait for review:
// the workspace is on its trial, and no large mailing of its was approved
// before.
func needsReview(ctx context.Context, tx pgx.Tx, settings messagingdb.MailSetting, count int) (bool, error) {
	if count <= ReviewThreshold || settings.LargeSendApprovedAt != nil {
		return false, nil
	}
	billing, err := tenants.BillingOf(ctx, tx)
	if err != nil {
		return false, err
	}
	return billing.Status == tenants.BillingTrial, nil
}

// holdForReview makes a mailing wait for review instead of sending it,
// and records it.
func holdForReview(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, row messagingdb.Mailing, count int) (messagingdb.Mailing, error) {
	row, err := messagingdb.New(tx).HoldForReview(ctx, messagingdb.HoldForReviewParams{
		ID: row.ID, RequestedBy: uuid.NullUUID{UUID: userID, Valid: true},
		RecipientCount: pgtype.Int4{Int32: int32(count), Valid: true}, //nolint:gosec // bounded by the tenant's people
	})
	if err != nil {
		return row, err
	}
	return row, audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: userID, Action: "mailing.review_requested", EntityType: "mailing",
		EntityID: row.ID, Metadata: map[string]any{"recipients": count},
	})
}

// dailyRoom says how many more emails the workspace may send today, and
// when the day ends on its clock; limited is false when it is not on a
// trial and has no limit.
func dailyRoom(ctx context.Context, tx pgx.Tx, now time.Time) (room int, dayEnds time.Time, limited bool, err error) {
	billing, err := tenants.BillingOf(ctx, tx)
	if err != nil || billing.Status != tenants.BillingTrial {
		return 0, time.Time{}, false, err
	}
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return 0, time.Time{}, false, err
	}
	y, m, d := now.In(loc).Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	sent, err := messagingdb.New(tx).SentSince(ctx, start)
	if err != nil {
		return 0, time.Time{}, false, err
	}
	return max(DailyTrialLimit-int(sent), 0), start.AddDate(0, 0, 1), true, nil
}

// Review is a mailing waiting for review, as a reviewer sees it.
type Review struct {
	TenantID       uuid.UUID
	TenantName     string
	TenantKind     string
	MailingID      uuid.UUID
	FromName       string
	ReplyTo        string
	EN, FR         *Content
	RecipientCount int
	RequestedAt    time.Time
}

// Reviews lists the mailings waiting for review, oldest first. Platform
// administrators only.
func (s *Service) Reviews(ctx context.Context, user auth.User) ([]Review, error) {
	if !user.PlatformAdmin {
		return nil, ErrForbidden
	}
	var rows []messagingdb.MailingsInReviewRow
	err := database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = messagingdb.New(tx).MailingsInReview(ctx)
		return err
	})
	if err != nil {
		return nil, wrap("listing mailings in review", err)
	}
	out := make([]Review, len(rows))
	for i, r := range rows {
		out[i] = Review{
			TenantID: r.TenantID, TenantName: r.TenantName, TenantKind: r.TenantKind, MailingID: r.MailingID,
			FromName: r.FromName, ReplyTo: r.ReplyTo, RecipientCount: int(r.RecipientCount), RequestedAt: r.RequestedAt,
		}
		// A language the mailing is not written in comes back empty.
		if r.SubjectEn != "" && r.BodyEn != "" {
			out[i].EN = &Content{Subject: r.SubjectEn, Body: r.BodyEn}
		}
		if r.SubjectFr != "" && r.BodyFr != "" {
			out[i].FR = &Content{Subject: r.SubjectFr, Body: r.BodyFr}
		}
	}
	return out, nil
}

// Decide approves or refuses a mailing waiting for review. Platform
// administrators only; refusing needs a note. Approving schedules it for
// now as the person who sent it, who is emailed either way. ErrNotFound
// unless it is waiting for review.
func (s *Service) Decide(ctx context.Context, user auth.User, tenantID, mailingID uuid.UUID, approve bool, note string) error {
	if !user.PlatformAdmin {
		return ErrForbidden
	}
	note = strings.TrimSpace(note)
	if !approve && note == "" {
		return invalid("note", "A note is required to refuse a mailing.")
	}
	if utf8.RuneCountInString(note) > MaxReviewNote {
		return invalid("note", "The note must be at most 500 characters.")
	}
	if approve {
		note = ""
	}
	err := database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		rows, err := messagingdb.New(tx).ReviewMailing(ctx, messagingdb.ReviewMailingParams{
			TenantID: tenantID, MailingID: mailingID, Approve: approve, Note: note,
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return ErrNotFound
		}
		sender := rows[0].RequestedBy
		if approve {
			at := rows[0].ScheduledAt
			send := ScheduledSendArgs{TenantID: tenantID, MailingID: mailingID, UserID: sender, At: at}
			if _, err := s.inserter.InsertTx(ctx, tx, send, &river.InsertOpts{ScheduledAt: at}); err != nil {
				return err
			}
		}
		if _, err := s.inserter.InsertTx(ctx, tx, ReviewNoticeArgs{TenantID: tenantID, MailingID: mailingID, UserID: sender, Approved: approve}, nil); err != nil {
			return err
		}
		event := adminlog.Event{Action: adminlog.MailingReviewApproved, Target: adminlog.TargetMailing, TargetID: mailingID, TenantID: tenantID}
		if !approve {
			event.Action = adminlog.MailingReviewRefused
		}
		return adminlog.Record(ctx, tx, event)
	})
	if errors.Is(err, ErrNotFound) {
		return err
	}
	return wrap("reviewing a mailing", err)
}

// ReviewNoticeArgs is the job that tells the person who sent a mailing
// what its review decided.
type ReviewNoticeArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	MailingID uuid.UUID `json:"mailing_id"`
	UserID    uuid.UUID `json:"user_id"`
	Approved  bool      `json:"approved"`
}

// Kind is the job's name.
func (ReviewNoticeArgs) Kind() string { return "mailing.review_notice" }

// kindReview is the automatic_sends kind of a review notice: at most one
// per mailing and outcome.
const kindReview AutomaticKind = "review"

// ReviewNoticeWorker emails the outcome of a review, in English and
// French, with a link to the mailing.
type ReviewNoticeWorker struct {
	river.WorkerDefaults[ReviewNoticeArgs]
	DB     DB
	Mailer Mailer
}

// Work sends the notice, unless it was sent already or the person has no
// address.
func (w *ReviewNoticeWorker) Work(ctx context.Context, job *river.Job[ReviewNoticeArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	to, err := memberEmail(ctx, w.DB, a.TenantID, a.UserID)
	if err != nil || to == "" {
		return wrap("reading the sender's address", err)
	}
	var name, lang, mailing, refusal string
	err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		if lang, err = tenants.LocaleOf(ctx, tx); err != nil {
			return err
		}
		row, err := messagingdb.New(tx).GetMailing(ctx, a.MailingID)
		if err != nil {
			return err
		}
		mailing = row.Name
		if row.ReviewRefusal != nil {
			refusal = *row.ReviewRefusal
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // deleted since
	}
	if err != nil {
		return wrap("reading a reviewed mailing", err)
	}
	outcome := "approved"
	if !a.Approved {
		outcome = "refused"
	}
	var id uuid.UUID
	err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		var err error
		id, err = messagingdb.New(tx).StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
			Kind: string(kindReview), Occasion: "review:" + a.MailingID.String() + ":" + outcome,
			UserID: uuid.NullUUID{UUID: a.UserID, Valid: true}, Email: to, Language: lang,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // told already
	}
	if err != nil {
		return wrap("recording a review notice", err)
	}
	providerID, sendErr := w.Mailer.Sender.Send(ctx, w.Mailer.reviewNotice(a, name, lang, mailing, refusal, to, id))
	return finishSend(ctx, w.DB, a.TenantID, kindReview, id, providerID, sendErr)
}

type reviewWords struct {
	subject, hello, body, after, button, sentFor string
}

var reviewText = map[bool]map[string]reviewWords{
	true: {
		"en": {
			subject: "Your mailing was approved",
			body:    "Writ reviewed “%s” for %s, and it is being sent now. During the free trial, at most 200 emails go out a day, so a large mailing takes a few days. Your next mailings will not wait for review.",
		},
		"fr": {
			subject: "Votre envoi a été approuvé",
			body:    "Writ a examiné « %s » pour %s, et il est en cours d’envoi. Pendant l’essai gratuit, au plus 200 courriels partent par jour : un envoi important prend donc quelques jours. Vos prochains envois n’attendront pas d’examen.",
		},
	},
	false: {
		"en": {
			subject: "Your mailing was not sent",
			body:    "Writ reviewed “%s” for %s and did not send it. It is a draft again. Writ’s note: %s",
			after:   "You can change it and send it again, or reply to this email if you have questions.",
		},
		"fr": {
			subject: "Votre envoi n’a pas été fait",
			body:    "Writ a examiné « %s » pour %s et ne l’a pas envoyé. C’est de nouveau un brouillon. Note de Writ : %s",
			after:   "Vous pouvez le modifier et l’envoyer de nouveau, ou répondre à ce courriel si vous avez des questions.",
		},
	},
}

var reviewCommon = map[string]reviewWords{
	"en": {hello: "Hello,", button: "Open the mailing", sentFor: "Sent by Writ to the person who sent the mailing for %s."},
	"fr": {hello: "Bonjour,", button: "Ouvrir l’envoi", sentFor: "Envoyé par Writ à la personne qui a fait l’envoi pour %s."},
}

// reviewNotice renders a review notice, in English and then French, each
// linking to the mailing in the web app in that language.
func (m Mailer) reviewNotice(a ReviewNoticeArgs, tenantName, language, mailing, refusal, to string, sendID uuid.UUID) Email {
	var subjects []string
	var text strings.Builder
	var sections []writSection
	for i, lang := range []string{language} {
		words, common := reviewText[a.Approved][lang], reviewCommon[lang]
		link := m.WebURL + "/" + lang + "/app/email/" + a.MailingID.String()
		body := sprintf(words.body, mailing, tenantName)
		if !a.Approved {
			body = sprintf(words.body, mailing, tenantName, refusal)
		}
		sentFor := sprintf(common.sentFor, tenantName)
		subjects = append(subjects, words.subject)
		paragraphs := []string{common.hello, body}
		if words.after != "" {
			paragraphs = append(paragraphs, words.after)
		}
		if i > 0 {
			text.WriteString("\n----------\n\n")
		}
		text.WriteString(strings.Join(paragraphs, "\n\n") + "\n\n" + common.button + ": " + link + "\n\n")
		text.WriteString("-- \n" + sentFor + "\n")
		sections = append(sections, writSection{Lang: lang, Paragraphs: paragraphs, Link: link, Button: common.button, SentFor: sentFor})
	}
	subject := strings.Join(subjects, " · ")
	var html bytes.Buffer
	// The template and its data are Writ's own; executing cannot fail
	// except on a programming error, which the tests catch.
	_ = writPage.Execute(&html, map[string]any{"Lang": language, "Subject": subject, "Sections": sections})
	return Email{
		From: m.From, FromName: "Writ", To: to, Subject: subject, Text: text.String(), HTML: html.String(),
		Tags: map[string]string{"tenant": a.TenantID.String(), "automatic": string(kindReview), "recipient": sendID.String()},
	}
}

// ReviewsWaiting counts the mailings waiting for review, for the admin
// panel (decision 0076). tx must come from database.WithUser for a
// platform administrator; the database refuses anyone else.
func ReviewsWaiting(ctx context.Context, tx pgx.Tx) (int64, error) {
	n, err := messagingdb.New(tx).CountMailingsInReview(ctx)
	if err != nil {
		return 0, wrap("counting mailings in review", err)
	}
	return n, nil
}

// MailingsSent counts a workspace's mailings sent since since and the
// emails they went to, for the admin panel (decision 0077). tx must come
// from database.WithUser for a platform administrator.
func MailingsSent(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, since time.Time) (mailings, emails int64, err error) {
	r, err := messagingdb.New(tx).PlatformMailingsSent(ctx, messagingdb.PlatformMailingsSentParams{TenantID: tenantID, Since: since})
	if err != nil {
		return 0, 0, wrap("counting a workspace's mailings", err)
	}
	return r.Mailings, r.Recipients, nil
}

// WorkspaceEmail is how many emails one workspace sent in the last month
// and week, and how many of those bounced or drew a complaint. Counts
// only, never an address.
type WorkspaceEmail struct {
	TenantID   uuid.UUID
	TenantName string
	Month      EmailCounts
	Week       EmailCounts
}

// EmailCounts is emails sent, bounced and complained about.
type EmailCounts struct {
	Sent, Bounced, Complained int64
}

// EmailHealth counts each workspace's mailings and automatic messages
// sent since month, with those sent since week, for the admin panel
// (decision 0079). Workspaces that sent nothing are left out. tx must
// come from database.WithUser for a platform administrator.
func EmailHealth(ctx context.Context, tx pgx.Tx, month, week time.Time) ([]WorkspaceEmail, error) {
	rows, err := messagingdb.New(tx).PlatformEmailHealth(ctx, messagingdb.PlatformEmailHealthParams{Month: month, Week: week})
	if err != nil {
		return nil, wrap("counting email for the admin panel", err)
	}
	out := make([]WorkspaceEmail, len(rows))
	for i, r := range rows {
		out[i] = WorkspaceEmail{
			TenantID: r.TenantID, TenantName: r.TenantName,
			Month: EmailCounts{Sent: r.SentMonth, Bounced: r.BouncedMonth, Complained: r.ComplainedMonth},
			Week:  EmailCounts{Sent: r.SentWeek, Bounced: r.BouncedWeek, Complained: r.ComplainedWeek},
		}
	}
	return out, nil
}
