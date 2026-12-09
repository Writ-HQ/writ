package messaging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// A mailing's picture (decision 0052): one JPEG, shown above the text and
// sent inside each email (multipart/related, cid:), never loaded from a
// server, so nothing learns who opened it. Cleaned as a form's picture is
// (social.CleanPicture), then made to fit MaxPictureWidth by
// MaxPictureHeight, since every recipient gets a copy.

const (
	// MaxPictureBytes is the largest picture accepted.
	MaxPictureBytes = social.MaxPictureBytes
	// MaxPictureWidth is the widest a kept picture is: twice the width an
	// email shows it at.
	MaxPictureWidth = 1200
	// MaxPictureHeight is the tallest a kept picture is.
	MaxPictureHeight = 1600
	// MaxAltLength is the longest description, in characters.
	MaxAltLength = 300
	// PictureLinkLifetime is how long a link to a picture works.
	PictureLinkLifetime = 5 * time.Minute
	// pictureQuality is the JPEG quality a fitted picture is kept at.
	pictureQuality = 85
	// pictureCID names the picture inside each email.
	pictureCID = "picture@writ"
)

// ErrNoFiles means this server keeps no files, so mailings have no
// pictures.
var ErrNoFiles = errors.New("messaging: this server keeps no files")

// Picture is a mailing's picture.
type Picture struct {
	ID            uuid.UUID
	Width, Height int
	// Key is the file's key in the store; never sent to clients.
	Key string
}

// PictureFile is a picture to send: a link to it, or the file itself when
// the store has no links.
type PictureFile struct {
	URL  string
	Data []byte
}

// WithFiles gives the service a file store, for pictures. Without one,
// setting a picture is ErrNoFiles.
func (s *Service) WithFiles(store files.Store) *Service {
	s.files = store
	return s
}

// SetPicture gives a draft its picture, in place of any it had.
func (s *Service) SetPicture(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, data []byte) (Mailing, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Mailing{}, err
	}
	if s.files == nil {
		return Mailing{}, ErrNoFiles
	}
	clean, _, _, err := social.CleanPicture(data)
	if err != nil {
		var bad *social.InvalidError
		if errors.As(err, &bad) {
			return Mailing{}, invalid("file", bad.Message)
		}
		return Mailing{}, err
	}
	fitted, width, height, err := fitPicture(clean, MaxPictureWidth, MaxPictureHeight)
	if err != nil {
		return Mailing{}, err
	}
	pictureID, err := uuid.NewV7()
	if err != nil {
		return Mailing{}, err
	}
	key := files.MailingPictureKey(m.Tenant.ID, pictureID)
	// The file first, then the row: a row never points at nothing.
	if err := s.files.Put(ctx, key, fitted); err != nil {
		return Mailing{}, fmt.Errorf("messaging: keeping a picture: %w", err)
	}
	out, old, err := s.setPicture(ctx, user, m, id, messagingdb.SetMailingPictureParams{
		PictureID: uuid.NullUUID{UUID: pictureID, Valid: true}, PictureKey: &key,
		PictureWidth:  pgtype.Int4{Int32: int32(width), Valid: true},  //nolint:gosec // at most MaxPictureWidth
		PictureHeight: pgtype.Int4{Int32: int32(height), Valid: true}, //nolint:gosec // at most MaxPictureHeight
	})
	if err != nil {
		if delErr := s.files.Delete(context.WithoutCancel(ctx), key); delErr != nil {
			err = errors.Join(err, delErr)
		}
		return Mailing{}, err
	}
	s.forget(ctx, old)
	return out, nil
}

// RemovePicture takes a draft's picture away.
func (s *Service) RemovePicture(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Mailing, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Mailing{}, err
	}
	out, old, err := s.setPicture(ctx, user, m, id, messagingdb.SetMailingPictureParams{})
	if err != nil {
		return Mailing{}, err
	}
	s.forget(ctx, old)
	return out, nil
}

// setPicture changes a draft's row and returns the key of the picture it
// had.
func (s *Service) setPicture(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p messagingdb.SetMailingPictureParams) (Mailing, string, error) {
	var out Mailing
	var old string
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		cur, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if Status(cur.Status) != StatusDraft {
			return ErrNotDraft
		}
		if cur.PictureKey != nil {
			old = *cur.PictureKey
		}
		p.ID = id
		row, err := q.SetMailingPicture(ctx, p)
		if err != nil {
			return err
		}
		out = toMailing(row, nil)
		return nil
	})
	return out, old, wrap("changing a mailing's picture", err)
}

// forget removes a picture no mailing points at any more. If that fails
// the file stays, with ids only in its name, and nothing links to it.
func (s *Service) forget(ctx context.Context, key string) {
	if key == "" || s.files == nil {
		return
	}
	_ = s.files.Delete(context.WithoutCancel(ctx), key)
}

// PictureFile returns a mailing's picture, for the team to see.
func (s *Service) PictureFile(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (PictureFile, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return PictureFile{}, err
	}
	if s.files == nil {
		return PictureFile{}, ErrNotFound
	}
	var key string
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetMailing(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if row.PictureKey == nil {
			return ErrNotFound
		}
		key = *row.PictureKey
		return nil
	})
	if err != nil {
		return PictureFile{}, wrap("reading a mailing's picture", err)
	}
	link, err := s.files.DownloadURL(ctx, key, "", PictureLinkLifetime)
	if err != nil {
		return PictureFile{}, fmt.Errorf("messaging: linking to a picture: %w", err)
	}
	if link != "" {
		return PictureFile{URL: link}, nil
	}
	data, err := s.files.Get(ctx, key)
	if errors.Is(err, files.ErrNotFound) {
		return PictureFile{}, ErrNotFound
	}
	if err != nil {
		return PictureFile{}, fmt.Errorf("messaging: reading a picture: %w", err)
	}
	return PictureFile{Data: data}, nil
}

// fitPicture makes a JPEG fit within maxW by maxH, keeping its shape, and
// returns it with its size. One that already fits is kept as it is.
func fitPicture(data []byte, maxW, maxH int) ([]byte, int, int, error) {
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("messaging: reading a cleaned picture: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return data, w, h, nil
	}
	nw, nh := maxW, h*maxW/w
	if nh > maxH {
		nw, nh = w*maxH/h, maxH
	}
	nw, nh = max(nw, 1), max(nh, 1)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(src, nw, nh), &jpeg.Options{Quality: pictureQuality}); err != nil {
		return nil, 0, 0, fmt.Errorf("messaging: fitting a picture: %w", err)
	}
	return out.Bytes(), nw, nh, nil
}

// shrink scales src down to w by h, each new pixel the average of the
// source pixels it covers (a box filter): plain, and sharp enough for
// making a picture smaller, which is all Writ does.
func shrink(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := y*sh/h, max((y+1)*sh/h, y*sh/h+1)
		for x := range w {
			x0, x1 := x*sw/w, max((x+1)*sw/w, x*sw/w+1)
			var r, g, bl, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, _ := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r, g, bl, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), n+1
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i] = uint8(r / n >> 8)    //nolint:gosec // an average of 16-bit values, shifted to 8
			dst.Pix[i+1] = uint8(g / n >> 8)  //nolint:gosec // as above
			dst.Pix[i+2] = uint8(bl / n >> 8) //nolint:gosec // as above
			dst.Pix[i+3] = 0xff
		}
	}
	return dst
}
