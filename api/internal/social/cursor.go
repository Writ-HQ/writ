package social

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"time"

	"github.com/google/uuid"
)

// Cursors are opaque to clients and carry no personal data: an id, and
// for an order by a time that changes, that time.
//
// An id cursor (16 bytes) is the id of the last row on the previous page,
// for orders whose key never changes: accounts and posts by id, messages
// by when they were sent.
//
// A keyed cursor (24 bytes) is the id of the last row followed by the
// time it was ordered by when the page was read, as microseconds since
// the Unix epoch, big-endian; math.MinInt64 means no time. Posts in
// schedule order (scheduled_for changes when a post is edited) and
// conversations (last_message_at changes whenever a message arrives) use
// it, so the next page starts where the previous one ended, wherever its
// last row has moved since.
//
// The two have different lengths, so a cursor from one order is refused
// with the other.

const (
	idCursorLen    = 16
	keyedCursorLen = idCursorLen + 8
	noTime         = math.MinInt64
)

func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(cursor string) (uuid.NullUUID, error) {
	if cursor == "" {
		return uuid.NullUUID{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) != idCursorLen {
		return uuid.NullUUID{}, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.NullUUID{}, ErrInvalidCursor
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

// keyedCursor is where a page in time order ended: the last row's id and
// the time it was ordered by (nil for none).
type keyedCursor struct {
	ID uuid.NullUUID
	At *time.Time
}

func encodeKeyedCursor(id uuid.UUID, at *time.Time) string {
	raw := make([]byte, keyedCursorLen)
	copy(raw, id[:])
	micros := int64(noTime)
	if at != nil {
		micros = at.UnixMicro()
	}
	binary.BigEndian.PutUint64(raw[idCursorLen:], uint64(micros)) //nolint:gosec // the bits, read back as int64
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeKeyedCursor(cursor string) (keyedCursor, error) {
	if cursor == "" {
		return keyedCursor{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) != keyedCursorLen {
		return keyedCursor{}, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw[:idCursorLen])
	if err != nil || id == uuid.Nil {
		return keyedCursor{}, ErrInvalidCursor
	}
	c := keyedCursor{ID: uuid.NullUUID{UUID: id, Valid: true}}
	if micros := int64(binary.BigEndian.Uint64(raw[idCursorLen:])); micros != noTime { //nolint:gosec // written from an int64
		at := time.UnixMicro(micros).UTC()
		if at.Year() < 1 || at.Year() > 9999 { // forged: no row has such a time
			return keyedCursor{}, ErrInvalidCursor
		}
		c.At = &at
	}
	return c, nil
}

func pageSize(limit int) int {
	if limit <= 0 {
		return DefaultPageSize
	}
	return limit
}
