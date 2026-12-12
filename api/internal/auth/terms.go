package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// TermsRecords keeps who agreed to which version of Writ's legal pages
// (decision 0074). *TermsRecords implements signin.Terms.
type TermsRecords struct {
	db DB
}

// NewTermsRecords returns a TermsRecords. db is the application pool.
func NewTermsRecords(db DB) *TermsRecords { return &TermsRecords{db: db} }

// Accepted records that the account with this identity provider subject,
// created a moment ago, agreed to the legal pages dated version at at.
// The account has no Writ user yet (it is made on the first request), so
// this makes it, as that request would: name and language now, the
// address from the provider's userinfo on first sight. language is "en"
// or "fr".
func (t *TermsRecords) Accepted(ctx context.Context, subject, displayName, language, version string, at time.Time) error {
	if language != "fr" {
		language = "en"
	}
	row, err := authdb.New(t.db).ProvisionUser(ctx, authdb.ProvisionUserParams{
		ExternalAuthID: subject,
		DisplayName:    displayName,
		Locale:         language,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("auth: provisioning returned no user")
	}
	if err != nil {
		return fmt.Errorf("auth: provisioning the user for the terms: %w", err)
	}
	return database.WithUser(ctx, t.db, row.ID, func(tx pgx.Tx) error {
		if _, err := authdb.New(tx).InsertTermsAcceptance(ctx, authdb.InsertTermsAcceptanceParams{Version: version, AcceptedAt: at}); err != nil {
			return fmt.Errorf("auth: recording the terms: %w", err)
		}
		return nil
	})
}
