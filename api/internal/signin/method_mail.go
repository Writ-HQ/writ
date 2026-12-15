package signin

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// The email that tells someone a way to sign in was added to or removed
// from their account (decision 0069), in Settings, while signing in, or
// by connecting a Google, Microsoft or Facebook account. It lets them
// notice one they did not make. Queued with the change's security event.

// MethodChangedArgs is the job that sends it. Method is a Method or a
// ProviderKind.
type MethodChangedArgs struct {
	UserID uuid.UUID `json:"user_id"`
	Added  bool      `json:"added"`
	Method string    `json:"method"`
}

// Kind is the job's name.
func (MethodChangedArgs) Kind() string { return "signin.method_changed" }

// InsertOpts tries for about a day.
func (MethodChangedArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// QueueMethodChanged returns the auth.Notify that queues the email.
func QueueMethodChanged(inserter jobs.Inserter) auth.Notify {
	return func(ctx context.Context, tx pgx.Tx, userID uuid.UUID, added bool, method string) error {
		if _, err := inserter.InsertTx(ctx, tx, MethodChangedArgs{UserID: userID, Added: added, Method: method}, nil); err != nil {
			return fmt.Errorf("signin: queuing an email: %w", err)
		}
		return nil
	}
}

// Contacts gives a user's verified address ("" for none, or a disabled
// account) and locale. *auth.PasswordResets implements it.
type Contacts interface {
	Contact(ctx context.Context, userID uuid.UUID) (address, locale string, err error)
}

// MethodChangedWorker sends the email.
type MethodChangedWorker struct {
	river.WorkerDefaults[MethodChangedArgs]
	Users  Contacts
	Mailer messaging.Mailer
}

// Work sends the email, in the person's language.
func (w *MethodChangedWorker) Work(ctx context.Context, job *river.Job[MethodChangedArgs]) error {
	to, locale, err := w.Users.Contact(ctx, job.Args.UserID)
	if err != nil || to == "" {
		return err
	}
	language := "en"
	if strings.HasPrefix(strings.ToLower(locale), "fr") {
		language = "fr"
	}
	return send(ctx, staticAddress(to), w.Mailer, job.Args.UserID, language, methodChangedWords(job.Args.Added, job.Args.Method), "/app/settings/sign-in")
}

// staticAddress is an Addresses that already knows the address.
type staticAddress string

func (a staticAddress) Address(context.Context, uuid.UUID) (string, error) { return string(a), nil }

// methodNames are what each method is called in a sentence.
var methodNames = map[string]map[string]string{
	"en": {
		string(MethodPasskey):     "a passkey",
		string(MethodApp):         "an authenticator app",
		string(MethodSecurityKey): "a security key",
		string(MethodProvider):    "an account at Google, Microsoft or Facebook",
		string(Google):            "a Google account",
		string(Microsoft):         "a Microsoft account",
		string(Facebook):          "a Facebook account",
	},
	"fr": {
		string(MethodPasskey):     "une clé d’accès",
		string(MethodApp):         "une application d’authentification",
		string(MethodSecurityKey): "une clé de sécurité",
		string(MethodProvider):    "un compte Google, Microsoft ou Facebook",
		string(Google):            "un compte Google",
		string(Microsoft):         "un compte Microsoft",
		string(Facebook):          "un compte Facebook",
	},
}

func methodName(language, method string) string {
	if name, ok := methodNames[language][method]; ok {
		return name
	}
	if language == "fr" {
		return "une façon de vous connecter"
	}
	return "a way to sign in"
}

// methodChangedWords words the email in both languages. Every sentence
// names a façon (feminine), so the French agrees whatever the method.
func methodChangedWords(added bool, method string) map[string]messaging.WritWords {
	if added {
		return map[string]messaging.WritWords{
			"en": {
				Subject: "A way to sign in was added to your Writ account",
				Paragraphs: []string{
					"Hello,",
					"A new way to sign in was just added to your Writ account: " + methodName("en", method) + ". If it was you, there is nothing to do.",
					"If it was not you, sign in, remove it under Settings, Your sign-in, and choose a new password.",
				},
				Button: "Check how you sign in",
			},
			"fr": {
				Subject: "Une façon de vous connecter a été ajoutée à votre compte Writ",
				Paragraphs: []string{
					"Bonjour,",
					"Une nouvelle façon de vous connecter vient d’être ajoutée à votre compte Writ : " + methodName("fr", method) + ". Si c’est vous, vous n’avez rien à faire.",
					"Si ce n’est pas vous, connectez-vous, retirez-la sous Paramètres, Votre connexion, et choisissez un nouveau mot de passe.",
				},
				Button: "Vérifier comment vous vous connectez",
			},
		}
	}
	return map[string]messaging.WritWords{
		"en": {
			Subject: "A way to sign in was removed from your Writ account",
			Paragraphs: []string{
				"Hello,",
				"A way to sign in was just removed from your Writ account: " + methodName("en", method) + ". If it was you, there is nothing to do.",
				"If it was not you, sign in, check how you sign in under Settings, Your sign-in, and choose a new password.",
			},
			Button: "Check how you sign in",
		},
		"fr": {
			Subject: "Une façon de vous connecter a été retirée de votre compte Writ",
			Paragraphs: []string{
				"Bonjour,",
				"Une façon de vous connecter vient d’être retirée de votre compte Writ : " + methodName("fr", method) + ". Si c’est vous, vous n’avez rien à faire.",
				"Si ce n’est pas vous, connectez-vous, vérifiez comment vous vous connectez sous Paramètres, Votre connexion, et choisissez un nouveau mot de passe.",
			},
			Button: "Vérifier comment vous vous connectez",
		},
	}
}
