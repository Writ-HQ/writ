package signin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// The emails of a password reset. The API gets Zitadel's code and queues
// the job, with the link's token encrypted again so that the database
// never holds one that works; the worker opens it with SIGNIN_STATE_KEY
// and sends it. The worker has no token for Zitadel.

// ResetLinkArgs is the job that emails a reset link.
type ResetLinkArgs struct {
	UserID   uuid.UUID `json:"user_id"`
	Language string    `json:"language"`
	// Sealed is the link's token, sealed (sealer.sealLink).
	Sealed string `json:"sealed"`
}

// Kind is the job's name.
func (ResetLinkArgs) Kind() string { return "signin.reset_link" }

// InsertOpts tries for a few minutes: the link lasts an hour.
func (ResetLinkArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 5} }

// PasswordChangedArgs is the job that tells someone their password was
// reset.
type PasswordChangedArgs struct {
	UserID   uuid.UUID `json:"user_id"`
	Language string    `json:"language"`
}

// Kind is the job's name.
func (PasswordChangedArgs) Kind() string { return "signin.password_changed" }

// InsertOpts tries for about a day.
func (PasswordChangedArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// ResetStore implements Resets.
type ResetStore struct {
	users    *auth.PasswordResets
	inserter jobs.Inserter
	sealer   *sealer
}

// NewResetStore returns a ResetStore; stateKey is SIGNIN_STATE_KEY.
func NewResetStore(users *auth.PasswordResets, inserter jobs.Inserter, stateKey []byte) (*ResetStore, error) {
	s, err := newSealer(stateKey)
	if err != nil {
		return nil, err
	}
	return &ResetStore{users: users, inserter: inserter, sealer: s}, nil
}

// SendLink implements Resets. An account disabled in Writ gets none.
func (r *ResetStore) SendLink(ctx context.Context, account Found, language, token string) error {
	sealed, err := r.sealer.sealLink(token)
	if err != nil {
		return err
	}
	err = r.users.AsUser(ctx, account.ID, account.Email, language, func(tx pgx.Tx, userID uuid.UUID) error {
		return r.insert(ctx, tx, ResetLinkArgs{UserID: userID, Language: language, Sealed: sealed})
	})
	if errors.Is(err, auth.ErrAccountDisabled) {
		return nil
	}
	return err
}

// Reset implements Resets.
func (r *ResetStore) Reset(ctx context.Context, subject, language string, change func() error) error {
	err := r.users.Reset(ctx, subject, func(tx pgx.Tx, userID uuid.UUID) error {
		if err := r.insert(ctx, tx, PasswordChangedArgs{UserID: userID, Language: language}); err != nil {
			return err
		}
		return change()
	})
	if errors.Is(err, auth.ErrAccountDisabled) {
		return ErrExpired
	}
	return err
}

func (r *ResetStore) insert(ctx context.Context, tx pgx.Tx, args river.JobArgs) error {
	if _, err := r.inserter.InsertTx(ctx, tx, args, nil); err != nil {
		return fmt.Errorf("signin: queuing an email: %w", err)
	}
	return nil
}

// Addresses gives a user's verified address, or "".
// *auth.PasswordResets implements it.
type Addresses interface {
	Address(ctx context.Context, userID uuid.UUID) (string, error)
}

// ResetLinkWorker emails reset links.
type ResetLinkWorker struct {
	river.WorkerDefaults[ResetLinkArgs]
	Users  Addresses
	Mailer messaging.Mailer
	sealer *sealer
	now    func() time.Time
}

// NewResetLinkWorker returns the worker. Without stateKey
// (SIGNIN_STATE_KEY) it can open no link, and its jobs wait, retrying.
func NewResetLinkWorker(users Addresses, mailer messaging.Mailer, stateKey []byte) (*ResetLinkWorker, error) {
	w := &ResetLinkWorker{Users: users, Mailer: mailer, now: time.Now}
	if len(stateKey) == 0 {
		return w, nil
	}
	var err error
	w.sealer, err = newSealer(stateKey)
	return w, err
}

// Work emails the link, unless it no longer works or the person has no
// address.
func (w *ResetLinkWorker) Work(ctx context.Context, job *river.Job[ResetLinkArgs]) error {
	if w.sealer == nil {
		return errors.New("signin: SIGNIN_STATE_KEY is not set")
	}
	token, err := w.sealer.openLink(job.Args.Sealed)
	if err != nil {
		return river.JobCancel(errState)
	}
	if _, err := w.sealer.open(token, w.now()); err != nil {
		return nil // too late to be of use
	}
	return send(ctx, w.Users, w.Mailer, job.Args.UserID, job.Args.Language, resetLinkWords, "/reset-password#"+token)
}

// PasswordChangedWorker tells people their password was reset.
type PasswordChangedWorker struct {
	river.WorkerDefaults[PasswordChangedArgs]
	Users  Addresses
	Mailer messaging.Mailer
}

// Work sends the email.
func (w *PasswordChangedWorker) Work(ctx context.Context, job *river.Job[PasswordChangedArgs]) error {
	return send(ctx, w.Users, w.Mailer, job.Args.UserID, job.Args.Language, passwordChangedWords, "/forgot-password")
}

func send(ctx context.Context, users Addresses, mailer messaging.Mailer, userID uuid.UUID, language string, words map[string]messaging.WritWords, path string) error {
	to, err := users.Address(ctx, userID)
	if err != nil || to == "" {
		return err
	}
	err = mailer.SendWrit(ctx, messaging.WritNotice{To: to, Language: language, Words: words, Path: path})
	if errors.Is(err, messaging.ErrRejected) {
		return river.JobCancel(err)
	}
	return err
}

var resetLinkWords = map[string]messaging.WritWords{
	"en": {
		Subject: "Choose a new Writ password",
		Paragraphs: []string{
			"Hello,",
			"Someone asked to choose a new password for your Writ account. If it was you, use this link within an hour. It works once.",
		},
		Button: "Choose a new password",
		After:  "If it was not you, ignore this email. Your password stays the same.",
	},
	"fr": {
		Subject: "Choisissez un nouveau mot de passe Writ",
		Paragraphs: []string{
			"Bonjour,",
			"Quelqu’un a demandé à choisir un nouveau mot de passe pour votre compte Writ. Si c’est vous, utilisez ce lien d’ici une heure. Il ne fonctionne qu’une fois.",
		},
		Button: "Choisir un nouveau mot de passe",
		After:  "Si ce n’est pas vous, ignorez ce courriel. Votre mot de passe reste le même.",
	},
}

var passwordChangedWords = map[string]messaging.WritWords{
	"en": {
		Subject: "Your Writ password was changed",
		Paragraphs: []string{
			"Hello,",
			"The password of your Writ account was just changed with a link sent to this address. If it was you, there is nothing to do.",
			"If it was not you, choose a new password now, and check who else can read your email.",
		},
		Button: "Choose a new password",
	},
	"fr": {
		Subject: "Votre mot de passe Writ a été changé",
		Paragraphs: []string{
			"Bonjour,",
			"Le mot de passe de votre compte Writ vient d’être changé au moyen d’un lien envoyé à cette adresse. Si c’est vous, vous n’avez rien à faire.",
			"Si ce n’est pas vous, choisissez un nouveau mot de passe maintenant, et vérifiez qui d’autre peut lire vos courriels.",
		},
		Button: "Choisir un nouveau mot de passe",
	},
}
