package signin

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/signin/signindb"
)

// SignUpArgs is the job that emails a sign-up its code, or that the
// address already has an account.
type SignUpArgs struct {
	SignUpID uuid.UUID `json:"sign_up_id"`
}

// Kind is the job's name.
func (SignUpArgs) Kind() string { return "signin.sign_up" }

// InsertOpts tries for a few minutes: the visitor is waiting.
func (SignUpArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 5} }

// SignUpStore implements SignUps, in the database. The address, the name
// and the code are sealed there with SIGNIN_STATE_KEY.
type SignUpStore struct {
	db       database.Beginner
	inserter jobs.Inserter
	sealer   *sealer
	now      func() time.Time
}

// NewSignUpStore returns a SignUpStore; stateKey is SIGNIN_STATE_KEY.
func NewSignUpStore(db database.Beginner, inserter jobs.Inserter, stateKey []byte) (*SignUpStore, error) {
	s, err := newSealer(stateKey)
	if err != nil {
		return nil, err
	}
	return &SignUpStore{db: db, inserter: inserter, sealer: s, now: time.Now}, nil
}

// in runs fn in a transaction that sees the sign-up with this id only.
func (s *SignUpStore) in(ctx context.Context, id uuid.UUID, fn func(tx pgx.Tx, q *signindb.Queries) error) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := signindb.New(tx)
		if err := q.NameSignUp(ctx, id.String()); err != nil {
			return err
		}
		return fn(tx, q)
	})
	if err == nil || errors.Is(err, ErrExpired) {
		return err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrExpired
	}
	return fmt.Errorf("signin: sign-up: %w", err)
}

// Start implements SignUps.
func (s *SignUpStore) Start(ctx context.Context, up SignUp, expires time.Time) (uuid.UUID, error) {
	plain, err := json.Marshal(up)
	if err != nil {
		return uuid.Nil, err
	}
	// Random: who knows the id may read the row.
	id, err := uuid.NewRandom()
	if err != nil {
		return uuid.Nil, err
	}
	sealed, err := s.sealer.sealBytes(plain, signUpAAD(id))
	if err != nil {
		return uuid.Nil, err
	}
	return id, s.in(ctx, id, func(tx pgx.Tx, q *signindb.Queries) error {
		if err := q.InsertSignUp(ctx, signindb.InsertSignUpParams{ID: id, Sealed: &sealed, ExpiresAt: expires}); err != nil {
			return err
		}
		_, err := s.inserter.InsertTx(ctx, tx, SignUpArgs{SignUpID: id}, nil)
		return err
	})
}

// Try implements SignUps. The try is counted before the code is compared,
// in a row lock, so tries at once cannot exceed the limit.
func (s *SignUpStore) Try(ctx context.Context, id uuid.UUID, code string) (bool, error) {
	right := false
	err := s.in(ctx, id, func(_ pgx.Tx, q *signindb.Queries) error {
		row, err := q.CountSignUpTry(ctx, signindb.CountSignUpTryParams{ID: id, Now: s.now()})
		if err != nil {
			return err
		}
		up, err := openSignUpRow(s.sealer, row)
		if err != nil {
			return err
		}
		right = !up.Existing && up.Code != "" && subtle.ConstantTimeCompare([]byte(up.Code), []byte(code)) == 1
		if !right {
			return nil // commits the count
		}
		return q.VerifySignUp(ctx, id)
	})
	return right && err == nil, err
}

// Verified implements SignUps.
func (s *SignUpStore) Verified(ctx context.Context, id uuid.UUID) (SignUp, error) {
	var up SignUp
	err := s.in(ctx, id, func(_ pgx.Tx, q *signindb.Queries) error {
		row, err := q.GetSignUp(ctx, signindb.GetSignUpParams{ID: id, Now: s.now()})
		if err != nil {
			return err
		}
		if row.VerifiedAt == nil {
			return ErrExpired
		}
		up, err = openSignUpRow(s.sealer, row)
		return err
	})
	return up, err
}

// Finish implements SignUps.
func (s *SignUpStore) Finish(ctx context.Context, id uuid.UUID) error {
	return s.in(ctx, id, func(_ pgx.Tx, q *signindb.Queries) error { return q.FinishSignUp(ctx, id) })
}

// pending is a sign-up whose email can still be of use (ErrExpired if
// not).
func (s *SignUpStore) pending(ctx context.Context, id uuid.UUID) (SignUp, error) {
	var up SignUp
	err := s.in(ctx, id, func(_ pgx.Tx, q *signindb.Queries) error {
		row, err := q.GetSignUp(ctx, signindb.GetSignUpParams{ID: id, Now: s.now()})
		if err != nil {
			return err
		}
		up, err = openSignUpRow(s.sealer, row)
		return err
	})
	return up, err
}

// signUpAAD binds what is sealed to its row.
func signUpAAD(id uuid.UUID) []byte { return []byte("writ/sign-up/v1/" + id.String()) }

func openSignUpRow(s *sealer, row signindb.SignUp) (SignUp, error) {
	if row.Sealed == nil {
		return SignUp{}, ErrExpired
	}
	plain, err := s.openBytes(*row.Sealed, signUpAAD(row.ID))
	if err != nil {
		return SignUp{}, err
	}
	var up SignUp
	return up, json.Unmarshal(plain, &up)
}

// PurgeSignUps removes the sign-ups that ran out before the time, for the
// purge tool.
func PurgeSignUps(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	n, err := signindb.New(tx).PurgeSignUps(ctx, before)
	if err != nil {
		return 0, fmt.Errorf("signin: purging sign-ups: %w", err)
	}
	return n, nil
}

// SignUpWorker emails sign-ups.
type SignUpWorker struct {
	river.WorkerDefaults[SignUpArgs]
	Mailer messaging.Mailer
	store  *SignUpStore
}

// NewSignUpWorker returns the worker. Without stateKey (SIGNIN_STATE_KEY)
// it can read no sign-up, and its jobs wait, retrying.
func NewSignUpWorker(db database.Beginner, mailer messaging.Mailer, stateKey []byte) (*SignUpWorker, error) {
	w := &SignUpWorker{Mailer: mailer}
	if len(stateKey) == 0 {
		return w, nil
	}
	var err error
	w.store, err = NewSignUpStore(db, nil, stateKey)
	return w, err
}

// Work sends the email, unless the sign-up has run out.
func (w *SignUpWorker) Work(ctx context.Context, job *river.Job[SignUpArgs]) error {
	if w.store == nil {
		return errors.New("signin: SIGNIN_STATE_KEY is not set")
	}
	up, err := w.store.pending(ctx, job.Args.SignUpID)
	if errors.Is(err, ErrExpired) {
		return nil
	}
	if errors.Is(err, errState) {
		return river.JobCancel(errState)
	}
	if err != nil {
		return err
	}
	err = w.Mailer.SendWrit(ctx, signUpNotice(up))
	if errors.Is(err, messaging.ErrRejected) {
		return river.JobCancel(err)
	}
	return err
}

func signUpNotice(up SignUp) messaging.WritNotice {
	if up.For != "" {
		return emailChangeNotice(up)
	}
	n := messaging.WritNotice{To: up.Email, Language: up.Language, Words: haveAccountWords, Path: "/login"}
	if up.Existing {
		return n
	}
	n.Path = ""
	n.Words = map[string]messaging.WritWords{
		"en": {
			Subject: "Your code to create a Writ account",
			Paragraphs: []string{
				"Hello,",
				"Enter this code on the page where you are creating your Writ account:",
				up.Code,
				"It works for 30 minutes. Writ will never ask you for it by phone or email.",
			},
			After: "If you did not ask for it, ignore this email. No account is created without it.",
		},
		"fr": {
			Subject: "Votre code pour créer un compte Writ",
			Paragraphs: []string{
				"Bonjour,",
				"Entrez ce code sur la page où vous créez votre compte Writ :",
				up.Code,
				"Il fonctionne pendant 30 minutes. Writ ne vous le demandera jamais par téléphone ni par courriel.",
			},
			After: "Si vous ne l’avez pas demandé, ignorez ce courriel. Aucun compte n’est créé sans ce code.",
		},
	}
	return n
}

var haveAccountWords = map[string]messaging.WritWords{
	"en": {
		Subject: "You already have a Writ account",
		Paragraphs: []string{
			"Hello,",
			"Someone asked to create a Writ account with this address, which already has one. If it was you, log in instead. If you have forgotten your password, the login page helps you choose a new one.",
		},
		Button: "Log in",
		After:  "If it was not you, ignore this email. Nothing has changed.",
	},
	"fr": {
		Subject: "Vous avez déjà un compte Writ",
		Paragraphs: []string{
			"Bonjour,",
			"Quelqu’un a demandé à créer un compte Writ avec cette adresse, qui en a déjà un. Si c’est vous, connectez-vous plutôt. Si vous avez oublié votre mot de passe, la page de connexion vous aide à en choisir un nouveau.",
		},
		Button: "Se connecter",
		After:  "Si ce n’est pas vous, ignorez ce courriel. Rien n’a changé.",
	},
}
