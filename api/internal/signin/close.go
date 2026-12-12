package signin

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// The name a closed account keeps at Zitadel, which cannot delete users
// for the login client (decision 0078).
const (
	closedGivenName  = "Closed"
	closedFamilyName = "account"
)

// CloseAccount closes the account whose subject at Zitadel is subject and
// whose id in Writ is id, at Zitadel (decision 0078): it takes off the
// providers' accounts connected to it, so that they can sign up again,
// replaces its name, address and login name with placeholders made from
// id, which name nobody and free the address, and deactivates it. Zitadel
// cannot delete a user for the login client. Closing again finishes what
// was left undone; an account Zitadel does not know is already closed
// there. It implements platform.Provider.
func (s *Service) CloseAccount(ctx context.Context, subject string, id uuid.UUID) error {
	if subject == "" || id == uuid.Nil {
		return ErrInvalid
	}
	r, err := s.z.Registered(ctx, subject)
	switch {
	case errors.Is(err, ErrUnknownUser):
		return nil
	case err != nil:
		return fmt.Errorf("signin: closing an account: %w", err)
	}
	for _, l := range r.Links {
		if err := s.z.RemoveMethod(ctx, subject, MethodProvider, l.id()); err != nil && !errors.Is(err, ErrUnknownUser) {
			return fmt.Errorf("signin: closing an account: %w", err)
		}
	}
	placeholder := "closed-" + id.String()
	err = s.z.UpdateUser(ctx, subject, UserUpdate{
		GivenName: closedGivenName, FamilyName: closedFamilyName,
		Email: placeholder + "@invalid", Username: placeholder,
	})
	if err != nil && !errors.Is(err, ErrUnknownUser) {
		return fmt.Errorf("signin: closing an account: %w", err)
	}
	if err := s.z.DeactivateUser(ctx, subject); err != nil && !errors.Is(err, ErrUnknownUser) {
		return fmt.Errorf("signin: closing an account: %w", err)
	}
	return nil
}
