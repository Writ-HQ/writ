package contacts

import (
	"encoding/base64"

	"github.com/google/uuid"
)

// A cursor is the id of the last item on the previous page, encoded so
// that clients treat it as opaque. The next page starts after that item's
// place in the list order, which the query reads from the item itself.
// So a cursor never carries a name, which would put personal data in
// URLs. A forged one can only point at the tenant's own items: anything
// else matches nothing and gives an empty page.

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
