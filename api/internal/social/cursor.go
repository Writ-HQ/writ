package social

import (
	"encoding/base64"

	"github.com/google/uuid"
)

// A cursor is the id of the last row on the previous page. The next page
// starts after where that row is now.

func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(cursor string) (uuid.NullUUID, error) {
	if cursor == "" {
		return uuid.NullUUID{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.NullUUID{}, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.NullUUID{}, ErrInvalidCursor
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

func pageSize(limit int) int {
	if limit <= 0 {
		return DefaultPageSize
	}
	return limit
}
