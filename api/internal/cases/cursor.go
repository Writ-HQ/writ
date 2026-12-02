package cases

import (
	"encoding/base64"

	"github.com/google/uuid"
)

// A cursor is the id of the last item on the previous page, encoded so
// that clients treat it as opaque. It never carries anything but an id.

func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

// decodeCursor returns the zero UUID, meaning the first page, for "".
func decodeCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}
