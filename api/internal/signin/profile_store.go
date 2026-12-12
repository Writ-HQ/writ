package signin

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// EmailChangedArgs is the job that tells the old address it was replaced.
type EmailChangedArgs struct {
	UserID   uuid.UUID `json:"user_id"`
	Language string    `json:"language"`
	// Sealed is the old address, sealed with SIGNIN_STATE_KEY: the person
	// no longer has it, so the worker cannot read it from users.
	Sealed string `json:"sealed"`
}

// Kind is the job's name.
func (EmailChangedArgs) Kind() string { return "signin.email_changed" }

// InsertOpts tries for about a day.
func (EmailChangedArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// oldAddressAAD binds a sealed old address to its purpose.
var oldAddressAAD = []byte("writ/old-address/v1")

// ProfileStore implements Profiles.
type ProfileStore struct {
	users    *auth.ProfileChanges
	inserter jobs.Inserter
	sealer   *sealer
}

// NewProfileStore returns a ProfileStore; stateKey is SIGNIN_STATE_KEY.
func NewProfileStore(users *auth.ProfileChanges, inserter jobs.Inserter, stateKey []byte) (*ProfileStore, error) {
	s, err := newSealer(stateKey)
	if err != nil {
		return nil, err
	}
	return &ProfileStore{users: users, inserter: inserter, sealer: s}, nil
}

// Rename implements Profiles.
func (p *ProfileStore) Rename(ctx context.Context, userID uuid.UUID, name string) error {
	return p.users.Rename(ctx, userID, name)
}

// ChangeEmail implements Profiles.
func (p *ProfileStore) ChangeEmail(ctx context.Context, userID uuid.UUID, email, language string, change func() error) error {
	return p.users.ChangeEmail(ctx, userID, email, func(tx pgx.Tx, old string) error {
		if old != "" {
			sealed, err := p.sealer.sealBytes([]byte(old), oldAddressAAD)
			if err != nil {
				return err
			}
			if _, err := p.inserter.InsertTx(ctx, tx, EmailChangedArgs{UserID: userID, Language: language, Sealed: sealed}, nil); err != nil {
				return err
			}
		}
		return change()
	})
}

// EmailChangedWorker tells old addresses they were replaced.
type EmailChangedWorker struct {
	river.WorkerDefaults[EmailChangedArgs]
	Mailer messaging.Mailer
	sealer *sealer
}

// NewEmailChangedWorker returns the worker. Without stateKey
// (SIGNIN_STATE_KEY) it can open no address, and its jobs wait, retrying.
func NewEmailChangedWorker(mailer messaging.Mailer, stateKey []byte) (*EmailChangedWorker, error) {
	w := &EmailChangedWorker{Mailer: mailer}
	if len(stateKey) == 0 {
		return w, nil
	}
	var err error
	w.sealer, err = newSealer(stateKey)
	return w, err
}

// Work sends the email.
func (w *EmailChangedWorker) Work(ctx context.Context, job *river.Job[EmailChangedArgs]) error {
	if w.sealer == nil {
		return errors.New("signin: SIGNIN_STATE_KEY is not set")
	}
	old, err := w.sealer.openBytes(job.Args.Sealed, oldAddressAAD)
	if err != nil {
		return river.JobCancel(errState)
	}
	err = w.Mailer.SendWrit(ctx, messaging.WritNotice{To: string(old), Language: job.Args.Language, Words: emailChangedWords})
	if errors.Is(err, messaging.ErrRejected) {
		return river.JobCancel(err)
	}
	return err
}

// emailChangeNotice is the email to a new address: its code, or that it
// already has an account and cannot be used.
func emailChangeNotice(up SignUp) messaging.WritNotice {
	n := messaging.WritNotice{To: up.Email, Language: up.Language, Words: addressTakenWords}
	if up.Existing {
		return n
	}
	n.Words = map[string]messaging.WritWords{
		"en": {
			Subject: "Your code to change your Writ email address",
			Paragraphs: []string{
				"Hello,",
				"Enter this code on your Writ profile to make this your email address:",
				up.Code,
				"It works for 30 minutes. Writ will never ask you for it by phone or email.",
			},
			After: "If you did not ask for it, ignore this email. Nothing changes without it.",
		},
		"fr": {
			Subject: "Votre code pour changer votre adresse courriel Writ",
			Paragraphs: []string{
				"Bonjour,",
				"Entrez ce code dans votre profil Writ pour en faire votre adresse courriel :",
				up.Code,
				"Il fonctionne pendant 30 minutes. Writ ne vous le demandera jamais par téléphone ni par courriel.",
			},
			After: "Si vous ne l’avez pas demandé, ignorez ce courriel. Rien ne change sans ce code.",
		},
	}
	return n
}

var addressTakenWords = map[string]messaging.WritWords{
	"en": {
		Subject: "This address already has a Writ account",
		Paragraphs: []string{
			"Hello,",
			"Someone asked to move their Writ account to this address, which already has an account of its own. One address can belong to one account only, so nothing has changed.",
		},
		After: "If it was you, use another address, or sign in to the account this address already has.",
	},
	"fr": {
		Subject: "Cette adresse a déjà un compte Writ",
		Paragraphs: []string{
			"Bonjour,",
			"Quelqu’un a demandé à déplacer son compte Writ vers cette adresse, qui a déjà son propre compte. Une adresse ne peut appartenir qu’à un seul compte : rien n’a donc changé.",
		},
		After: "Si c’est vous, utilisez une autre adresse, ou connectez-vous au compte que cette adresse a déjà.",
	},
}

var emailChangedWords = map[string]messaging.WritWords{
	"en": {
		Subject: "Your Writ email address was changed",
		Paragraphs: []string{
			"Hello,",
			"The email address of your Writ account was just changed from this one to another. Writ's emails now go there, and you sign in with it.",
		},
		After: "If you did not change it, someone else may be using your account: tell the owner of your workspace, or Writ, at once.",
	},
	"fr": {
		Subject: "Votre adresse courriel Writ a été changée",
		Paragraphs: []string{
			"Bonjour,",
			"L’adresse courriel de votre compte Writ vient de passer de celle-ci à une autre. Les courriels de Writ y sont maintenant envoyés, et vous vous connectez avec elle.",
		},
		After: "Si vous ne l’avez pas changée, quelqu’un d’autre utilise peut-être votre compte : prévenez tout de suite le propriétaire de votre espace de travail, ou Writ.",
	},
}
