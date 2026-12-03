// Package files keeps the files Writ makes from people's data, import
// uploads and exports, outside the database (decision 0032): in Amazon S3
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
	// caller then sends the file itself.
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
)

// TenantPrefix is where all of a tenant's files are.
func TenantPrefix(tenantID uuid.UUID) string {
	return "tenants/" + tenantID.String() + "/"
}

// ImportsPrefix is a tenant's folder of import files.
func ImportsPrefix(tenantID uuid.UUID) string { return TenantPrefix(tenantID) + kindImports + "/" }

// ExportsPrefix is a tenant's folder of export files.
func ExportsPrefix(tenantID uuid.UUID) string { return TenantPrefix(tenantID) + kindExports + "/" }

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
	keyPattern    = regexp.MustCompile(`^tenants/` + uuidPattern + `/(imports|exports)/` + uuidPattern + `\.csv$`)
	prefixPattern = regexp.MustCompile(`^tenants/` + uuidPattern + `/((imports|exports)/)?$`)
)

// checkKey refuses anything but a key ImportKey or ExportKey makes, so a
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
