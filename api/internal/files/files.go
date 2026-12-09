// Package files keeps the files Writ makes from people's data, import
// uploads and exports, the pictures for posts (decision 0034) and the
// documents on cases (decision 0036), outside
// the database (decision 0032): in Amazon S3
// in ca-central-1 when deployed, in a folder in development and tests.
//
// Every file lives under its tenant's prefix, tenants/<tenant id>/, and
// is named by the row that owns it; the database records the key and
// checks its shape. The files are personal data: never log their
// contents. Keys hold ids only, so they may be logged.
package files

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Store keeps files by key.
type Store interface {
	// Put writes a file, replacing any with that key.
	Put(ctx context.Context, key string, data []byte) error
	// Get reads a file; ErrNotFound if there is none.
	Get(ctx context.Context, key string) ([]byte, error)
	// Delete removes files. Keys with no file are not an error.
	Delete(ctx context.Context, keys ...string) error
	// DeletePrefix removes every file whose key starts with prefix, a
	// tenant's prefix or a folder in it, and says how many it removed.
	DeletePrefix(ctx context.Context, prefix string) (int, error)
	// DownloadURL returns a link that downloads the file as filename until
	// ttl has passed, or "" when the store has no links (a folder): the
	// caller then sends the file itself. filename "" is a link that shows
	// the file rather than downloading it (a picture).
	DownloadURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error)
}

// ErrNotFound means there is no file with that key.
var ErrNotFound = errors.New("files: no such file")

// ErrInvalidKey means a key is not one Writ makes.
var ErrInvalidKey = errors.New("files: invalid key")

// The kinds of file, each a folder under the tenant's prefix.
const (
	kindImports = "imports"
	kindExports = "exports"
	kindMedia   = "media"
	kindCases   = "cases"
	kindMail    = "mail"
)

// TenantPrefix is where all of a tenant's files are.
func TenantPrefix(tenantID uuid.UUID) string {
	return "tenants/" + tenantID.String() + "/"
}

// ImportsPrefix is a tenant's folder of import files.
func ImportsPrefix(tenantID uuid.UUID) string { return TenantPrefix(tenantID) + kindImports + "/" }

// ExportsPrefix is a tenant's folder of export files.
func ExportsPrefix(tenantID uuid.UUID) string { return TenantPrefix(tenantID) + kindExports + "/" }

// MediaPrefix is a tenant's folder of pictures for posts.
func MediaPrefix(tenantID uuid.UUID) string { return TenantPrefix(tenantID) + kindMedia + "/" }

// CasesPrefix is a tenant's folder of case documents, one folder per case.
func CasesPrefix(tenantID uuid.UUID) string { return TenantPrefix(tenantID) + kindCases + "/" }

// MailKey is a forwarded email's whole message, kept until it is filed on
// a case (decision 0037). Migration 00042 checks that the case_emails row
// holds exactly this.
func MailKey(tenantID, emailID uuid.UUID) string {
	return TenantPrefix(tenantID) + kindMail + "/" + emailID.String() + ".eml"
}

// DocumentExtensions are the case documents' kinds of file, by content
// type. Migration 00041 checks the same.
var DocumentExtensions = map[string]string{
	"application/pdf": "pdf",
	"image/jpeg":      "jpg",
	"image/png":       "png",
	"image/heic":      "heic",
}

// DocumentKey is a case document's file. contentType is one of
// DocumentExtensions'; Migration 00041 checks that the case_documents row
// holds exactly this.
func DocumentKey(tenantID, caseID, documentID uuid.UUID, contentType string) (string, error) {
	ext, ok := DocumentExtensions[contentType]
	if !ok {
		return "", fmt.Errorf("%w: a document of type %q", ErrInvalidKey, contentType)
	}
	return CasesPrefix(tenantID) + caseID.String() + "/" + documentID.String() + "." + ext, nil
}

// TenantOfKey returns the tenant whose folder a key is in, for a key
// Writ makes; false for anything else.
func TenantOfKey(key string) (uuid.UUID, bool) {
	if checkKey(key) != nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(strings.Split(key, "/")[1])
	return id, err == nil
}

// MediaKey is a picture's file, always a JPEG (decision 0034). Migration
// 00039 checks that the social_media row holds exactly this.
func MediaKey(tenantID, mediaID uuid.UUID) string {
	return MediaPrefix(tenantID) + mediaID.String() + ".jpg"
}

// FormPictureKey is a signup form's picture, always a JPEG (decision
// 0045). Migration 00045 checks that the signup_forms row holds exactly
// this.
func FormPictureKey(tenantID, pictureID uuid.UUID) string {
	return TenantPrefix(tenantID) + "forms/" + pictureID.String() + ".jpg"
}

// MailingPictureKey is a mailing's picture, always a JPEG (decision
// 0052). Migration 00059 checks that the mailings row holds exactly this.
func MailingPictureKey(tenantID, pictureID uuid.UUID) string {
	return TenantPrefix(tenantID) + "mailings/" + pictureID.String() + ".jpg"
}

// ImportKey is an import's uploaded file. Migration 00038 checks that the
// imports row holds exactly this.
func ImportKey(tenantID, importID uuid.UUID) string {
	return ImportsPrefix(tenantID) + importID.String() + ".csv"
}

// ExportKey is an export's file, as ImportKey.
func ExportKey(tenantID, exportID uuid.UUID) string {
	return ExportsPrefix(tenantID) + exportID.String() + ".csv"
}

const uuidPattern = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

var (
	keyPattern = regexp.MustCompile(`^tenants/` + uuidPattern + `/((imports|exports)/` + uuidPattern + `\.csv|media/` +
		uuidPattern + `\.jpg|(forms|mailings)/` + uuidPattern + `\.jpg|cases/` + uuidPattern + `/` + uuidPattern + `\.(pdf|jpg|png|heic)|mail/` + uuidPattern + `\.eml)$`)
	prefixPattern = regexp.MustCompile(`^tenants/` + uuidPattern + `/((imports|exports|media|forms|mailings|cases|mail)/)?$`)
)

// checkKey refuses anything but a key ImportKey, ExportKey, MediaKey or
// DocumentKey makes, so a
// store never reads or writes outside a tenant's folders.
func checkKey(key string) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	return nil
}

// checkPrefix refuses anything but a tenant's prefix or one of its
// folders: never everyone's files.
func checkPrefix(prefix string) error {
	if !prefixPattern.MatchString(prefix) {
		return fmt.Errorf("%w: prefix %q", ErrInvalidKey, prefix)
	}
	return nil
}

// fileNamePattern is what a download may be called: ids, dates, letters.
var fileNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

// contentType is what a key's file is, from its extension: CSV, a
// picture or a PDF. The key has been checked.
func contentType(key string) string {
	switch key[strings.LastIndexByte(key, '.')+1:] {
	case "jpg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "heic":
		return "image/heic"
	case "pdf":
		return "application/pdf"
	case "eml":
		return "message/rfc822"
	}
	return "text/csv; charset=utf-8"
}

// checkFileName allows "" (a link that shows the file) or a name of ids,
// dates and letters.
func checkFileName(filename string) error {
	if filename != "" && !fileNamePattern.MatchString(filename) {
		return fmt.Errorf("files: invalid file name %q", filename)
	}
	return nil
}
