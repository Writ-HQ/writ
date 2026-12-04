package e2e

import (
	"context"
	"net/url"
	"time"

	"github.com/Writ-HQ/writ/api/internal/files"
)

// linkHost is where linkStore's links point. Nothing answers there: the
// tests read the file from testFiles by the key in the link.
const linkHost = "files.example.test"

// linkStore is a folder store that gives download links, as the S3 store
// does, so the API answers a download with a link.
type linkStore struct{ *files.Dir }

func (s linkStore) DownloadURL(_ context.Context, key, filename string, ttl time.Duration) (string, error) {
	q := url.Values{"filename": {filename}, "ttl": {ttl.String()}}
	return (&url.URL{Scheme: "https", Host: linkHost, Path: "/" + key, RawQuery: q.Encode()}).String(), nil
}
