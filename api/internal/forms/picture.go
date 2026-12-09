package forms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// A form's picture (decision 0045): one JPEG or PNG, kept as a fresh JPEG
// without metadata (social.CleanPicture) under the tenant's forms folder,
// and shown on the form's public page through the API, never from a
// public bucket.

// MaxPictureBytes is the largest picture accepted.
const MaxPictureBytes = social.MaxPictureBytes

// PictureLinkLifetime is how long a link to a form's picture works.
const PictureLinkLifetime = 5 * time.Minute

// ErrNoFiles means this server keeps no files, so forms have no pictures.
var ErrNoFiles = errors.New("forms: this server keeps no files")

// PictureFile is a picture to send: a link to it, or the file itself when
// the store has no links.
type PictureFile struct {
	URL  string
	Data []byte
}

// SetPicture gives a form a picture, in place of any it had.
func (s *Service) SetPicture(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, data []byte) (Form, error) {
	if err := allowed(m, tenants.FormManage); err != nil {
		return Form{}, err
	}
	if s.files == nil {
		return Form{}, ErrNoFiles
	}
	jpeg, width, height, err := social.CleanPicture(data)
	if err != nil {
		var bad *social.InvalidError
		if errors.As(err, &bad) {
			return Form{}, invalid("file", bad.Message)
		}
		return Form{}, err
	}
	pictureID, err := uuid.NewV7()
	if err != nil {
		return Form{}, err
	}
	key := files.FormPictureKey(m.Tenant.ID, pictureID)
	// The file first, then the row: a row never points at nothing.
	if err := s.files.Put(ctx, key, jpeg); err != nil {
		return Form{}, fmt.Errorf("forms: keeping a picture: %w", err)
	}
	out, old, err := s.setPicture(ctx, user, m, id, formsdb.SetPictureParams{
		PictureID: uuid.NullUUID{UUID: pictureID, Valid: true}, PictureKey: &key,
		PictureWidth:  pgtype.Int4{Int32: int32(width), Valid: true},  //nolint:gosec // at most social.MaxPicturePixels
		PictureHeight: pgtype.Int4{Int32: int32(height), Valid: true}, //nolint:gosec // as above
	}, "added")
	if err != nil {
		if delErr := s.files.Delete(context.WithoutCancel(ctx), key); delErr != nil {
			err = errors.Join(err, delErr)
		}
		return Form{}, err
	}
	s.forget(ctx, old)
	return out, nil
}

// RemovePicture takes a form's picture away.
func (s *Service) RemovePicture(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Form, error) {
	if err := allowed(m, tenants.FormManage); err != nil {
		return Form{}, err
	}
	out, old, err := s.setPicture(ctx, user, m, id, formsdb.SetPictureParams{}, "removed")
	if err != nil {
		return Form{}, err
	}
	s.forget(ctx, old)
	return out, nil
}

// setPicture changes the row and returns the key of the picture it had.
func (s *Service) setPicture(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p formsdb.SetPictureParams, change string) (Form, string, error) {
	var out Form
	var old string
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		cur, err := q.GetFormForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if cur.PictureKey != nil {
			old = *cur.PictureKey
		}
		p.ID = id
		row, err := q.SetPicture(ctx, p)
		if err != nil {
			return err
		}
		all, err := withStats(ctx, tx, []formsdb.SignupForm{row})
		if err != nil {
			return err
		}
		out = all[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "signup_form.updated", EntityType: "signup_form",
			EntityID: id, Metadata: map[string]any{"picture": change},
		})
	})
	return out, old, wrap("changing a form's picture", err)
}

// forget removes a picture no form points at any more. If that fails the
// file stays, with ids only in its name, and nothing links to it.
func (s *Service) forget(ctx context.Context, key string) {
	if key == "" || s.files == nil {
		return
	}
	_ = s.files.Delete(context.WithoutCancel(ctx), key)
}

// PublicPicture returns the picture of an open form, for its public page.
func (s *Service) PublicPicture(ctx context.Context, key string) (PictureFile, error) {
	if s.files == nil {
		return PictureFile{}, ErrNotFound
	}
	var fileKey string
	err := s.inForm(ctx, key, func(_ pgx.Tx, form formsdb.SignupForm, _ messaging.Settings) error {
		if form.PictureKey == nil {
			return ErrNotFound
		}
		fileKey = *form.PictureKey
		return nil
	})
	if err != nil {
		return PictureFile{}, wrap("reading a form's picture", err)
	}
	link, err := s.files.DownloadURL(ctx, fileKey, "", PictureLinkLifetime)
	if err != nil {
		return PictureFile{}, fmt.Errorf("forms: linking to a picture: %w", err)
	}
	if link != "" {
		return PictureFile{URL: link}, nil
	}
	data, err := s.files.Get(ctx, fileKey)
	if errors.Is(err, files.ErrNotFound) {
		return PictureFile{}, ErrNotFound
	}
	if err != nil {
		return PictureFile{}, fmt.Errorf("forms: reading a picture: %w", err)
	}
	return PictureFile{Data: data}, nil
}
