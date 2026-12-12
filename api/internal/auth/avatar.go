package auth

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// avatarPattern is the shape of an avatar id: a pack and a name, as the
// web app's set has them (decision 0073). The database checks it too.
// Which ids exist is the web app's business: it draws them, and shows the
// default face for one it does not know.
var avatarPattern = regexp.MustCompile(`^[a-z]{1,20}/[a-z0-9-]{1,40}$`)

// SetAvatar sets the face the user chose, or clears it with nil.
func (a *Accounts) SetAvatar(ctx context.Context, userID uuid.UUID, avatar *string) error {
	if avatar != nil && !avatarPattern.MatchString(*avatar) {
		return &InvalidError{Field: "avatar", Message: "must be a pack and a name, such as profiles/flower-bob"}
	}
	return database.WithUser(ctx, a.db, userID, func(tx pgx.Tx) error {
		n, err := authdb.New(tx).SetCurrentUserAvatar(ctx, avatar)
		if err != nil {
			return fmt.Errorf("auth: saving the avatar: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("auth: saving the avatar changed %d rows", n)
		}
		return nil
	})
}
