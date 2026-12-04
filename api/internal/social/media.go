package social

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the pictures for posts (decision 0034): uploaded through
// the API, kept in the file store as JPEGs without metadata, attached to
// posts with their alternative text.

// Media is an uploaded picture.
type Media struct {
	ID        uuid.UUID
	Width     int
	Height    int
	ByteSize  int
	CreatedAt time.Time
}

// PictureInput is a picture to attach to a post.
type PictureInput struct {
	MediaID uuid.UUID
	// AltText is nil for none.
	AltText *string
}

// PostPicture is a picture on a post.
type PostPicture struct {
	MediaID uuid.UUID
	AltText *string
	Width   int
	Height  int
	fileKey string
}

// MediaFile is a picture's file: a link to it, or the file itself when
// the store has no links.
type MediaFile struct {
	URL  string
	Data []byte
}

const (
	// MediaLinkLifetime is how long a link to a picture for the web app
	// works, as for exports.
	MediaLinkLifetime = 5 * time.Minute
	// PictureLinkLifetime is how long the link Meta fetches a picture
	// from works. Facebook fetches it during the call; Instagram while it
	// makes the container, which Writ waits for up to containerPatience.
	// Half an hour covers both, with room for a clock that differs.
	PictureLinkLifetime = 30 * time.Minute
	// LooseMediaKept is how long a picture on no post is kept before the
	// purge removes it: long enough to finish writing a post.
	LooseMediaKept = 24 * time.Hour
)

// Instagram's rules for a post (its content publishing reference).
const (
	instagramMaxCaptionRunes = 2200
	instagramMaxHashtags     = 30
	instagramMaxMentions     = 20
	// Aspect ratio, width over height: 4:5 to 1.91:1.
	instagramMinRatio = 4.0 / 5.0
	instagramMaxRatio = 1.91
)

var (
	hashtagPattern = regexp.MustCompile(`#[\p{L}\p{N}_]+`)
	mentionPattern = regexp.MustCompile(`@[A-Za-z0-9._]+`)
)

// errNoFiles: the server was started without a file store.
var errNoFiles = errors.New("social: no file store for pictures")

// UploadMedia keeps a picture for posts: checked, upright and without
// metadata (preparePicture), under the tenant's media folder.
func (s *Service) UploadMedia(ctx context.Context, user auth.User, m tenants.Membership, data []byte) (Media, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return Media{}, err
	}
	if s.opts.Files == nil {
		return Media{}, errNoFiles
	}
	pic, err := preparePicture(data)
	if err != nil {
		return Media{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Media{}, err
	}
	key := files.MediaKey(m.Tenant.ID, id)
	// The file first, then the row: a row never points at nothing. If the
	// row fails, the file goes; if that fails too, the error names the
	// key (ids only), and the file stays until removed by hand.
	if err := s.opts.Files.Put(ctx, key, pic.data); err != nil {
		return Media{}, fmt.Errorf("social: keeping a picture: %w", err)
	}
	var out Media
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := socialdb.New(tx).CreateMedia(ctx, socialdb.CreateMediaParams{
			ID: id, FileKey: key, ByteSize: int32(len(pic.data)), //nolint:gosec // at most MaxPictureBytes
			Width: int32(pic.width), Height: int32(pic.height), //nolint:gosec // at most MaxPicturePixels
			UploadedBy: user.ID,
		})
		if err != nil {
			return err
		}
		out = toMedia(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_media.uploaded", EntityType: "social_media", EntityID: id,
			Metadata: map[string]any{"bytes": len(pic.data), "width": pic.width, "height": pic.height},
		})
	})
	if err != nil {
		if delErr := s.opts.Files.Delete(context.WithoutCancel(ctx), key); delErr != nil {
			err = errors.Join(err, delErr)
		}
		return Media{}, wrap("recording a picture", err)
	}
	return out, nil
}

// MediaFileOf returns a link to a picture of the tenant's, for
// MediaLinkLifetime, or the file itself when the store has no links.
func (s *Service) MediaFileOf(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (MediaFile, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return MediaFile{}, err
	}
	if s.opts.Files == nil {
		return MediaFile{}, errNoFiles
	}
	var key string
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := socialdb.New(tx).GetMedia(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		key = row.FileKey
		return nil
	})
	if err != nil {
		return MediaFile{}, wrap("reading a picture", err)
	}
	link, err := s.opts.Files.DownloadURL(ctx, key, "", MediaLinkLifetime)
	if err != nil {
		return MediaFile{}, err
	}
	if link != "" {
		return MediaFile{URL: link}, nil
	}
	data, err := s.opts.Files.Get(ctx, key)
	if errors.Is(err, files.ErrNotFound) {
		return MediaFile{}, ErrNotFound
	}
	return MediaFile{Data: data}, err
}

func toMedia(r socialdb.SocialMedium) Media {
	return Media{ID: r.ID, Width: int(r.Width), Height: int(r.Height), ByteSize: int(r.ByteSize), CreatedAt: r.CreatedAt}
}

// checkPictureInputs checks a post's list of pictures on its own, and
// returns it with alternative text trimmed (empty is none).
func checkPictureInputs(in []PictureInput) ([]PictureInput, error) {
	if len(in) > MaxPictures {
		return nil, invalid("pictures", "pictures must be at most 10.")
	}
	seen := map[uuid.UUID]bool{}
	out := make([]PictureInput, len(in))
	for i, p := range in {
		if p.MediaID == uuid.Nil {
			return nil, &InvalidError{Field: "pictures", Required: true, Message: "each picture needs its media_id."}
		}
		if seen[p.MediaID] {
			return nil, invalid("pictures", "a picture may be on a post only once.")
		}
		seen[p.MediaID] = true
		out[i] = PictureInput{MediaID: p.MediaID}
		if p.AltText == nil {
			continue
		}
		alt := strings.TrimSpace(*p.AltText)
		switch {
		case alt == "":
			continue
		case !utf8.ValidString(alt) || strings.ContainsRune(alt, 0):
			return nil, invalid("pictures", "alt_text must be plain text.")
		case utf8.RuneCountInString(alt) > MaxAltTextRunes:
			return nil, invalid("pictures", "alt_text must be at most 1000 characters.")
		}
		out[i].AltText = &alt
	}
	return out, nil
}

// setPictures makes in a post's pictures, in order, in place of those it
// had. A picture must be one of the tenant's (row-level security hides
// the others) on no other post.
func setPictures(ctx context.Context, q *socialdb.Queries, postID uuid.UUID, in []PictureInput) error {
	if err := q.DetachPostMedia(ctx, uuid.NullUUID{UUID: postID, Valid: true}); err != nil {
		return err
	}
	for i, p := range in {
		n, err := q.AttachMedia(ctx, socialdb.AttachMediaParams{
			ID: p.MediaID, PostID: uuid.NullUUID{UUID: postID, Valid: true}, Position: pgInt2(i), AltText: p.AltText,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return invalid("pictures", "media_id is not one of the tenant's pictures, or is on another post.")
		}
	}
	return nil
}

func pgInt2(i int) pgtype.Int2 { return pgtype.Int2{Int16: int16(i), Valid: true} } //nolint:gosec // at most MaxPictures

// postPictures returns the pictures of these posts, each post's in order.
func postPictures(ctx context.Context, q *socialdb.Queries, postIDs []uuid.UUID) (map[uuid.UUID][]PostPicture, error) {
	out := map[uuid.UUID][]PostPicture{}
	if len(postIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListPostMedia(ctx, postIDs)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.PostID.UUID] = append(out[r.PostID.UUID], PostPicture{
			MediaID: r.ID, AltText: r.AltText, Width: int(r.Width), Height: int(r.Height), fileKey: r.FileKey,
		})
	}
	return out, nil
}

// checkForPlatform checks a post against its platform's rules: Instagram
// needs a picture, takes pictures from 4:5 to 1.91:1, and a caption of at
// most 2,200 characters, 30 hashtags and 20 mentions.
func checkForPlatform(p Platform, text string, link *string, pics []PostPicture) error {
	if p != Instagram {
		return nil
	}
	if len(pics) == 0 {
		return &InvalidError{Field: "pictures", Required: true, Message: "An Instagram post needs at least one picture."}
	}
	for _, pic := range pics {
		ratio := float64(pic.Width) / float64(pic.Height)
		if ratio < instagramMinRatio-0.005 || ratio > instagramMaxRatio+0.005 {
			return invalid("pictures", "Instagram takes pictures from 4:5 (tall) to 1.91:1 (wide): crop this one.")
		}
	}
	full := text
	if link != nil {
		full = caption(text, *link)
	}
	switch {
	case utf8.RuneCountInString(full) > instagramMaxCaptionRunes:
		return invalid("text", "An Instagram caption, with its link, must be at most 2200 characters.")
	case len(hashtagPattern.FindAllString(full, -1)) > instagramMaxHashtags:
		return invalid("text", "An Instagram caption may have at most 30 hashtags.")
	case len(mentionPattern.FindAllString(full, -1)) > instagramMaxMentions:
		return invalid("text", "An Instagram caption may mention at most 20 accounts.")
	}
	return nil
}

// PurgeLooseMedia removes for good the pictures that have been on no post
// since before, and returns their files' keys, to delete from the store
// once the transaction has committed. Only the purge tool calls it,
// inside database.WithPurge.
func PurgeLooseMedia(ctx context.Context, tx pgx.Tx, before time.Time) ([]string, error) {
	return socialdb.New(tx).PurgeLooseMedia(ctx, before)
}
