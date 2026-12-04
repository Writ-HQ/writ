package files

import (
	"context"
	"errors"
	"strings"
)

// FromEnv opens the store the environment names: FILES_BUCKET (S3, with
// FILES_REGION) when deployed, or FILES_DIR (a folder) in development.
// Exactly one is required: imports and exports have nowhere else to go.
func FromEnv(ctx context.Context, getenv func(string) string) (Store, error) {
	cfg, s3On, err := LoadConfig(getenv)
	if err != nil {
		return nil, err
	}
	dir := strings.TrimSpace(getenv("FILES_DIR"))
	switch {
	case s3On && dir != "":
		return nil, errors.New("FILES_BUCKET and FILES_DIR: set one; FILES_DIR (a folder) is for development only")
	case s3On:
		return NewS3(ctx, cfg, "")
	case dir != "":
		return NewDir(dir)
	}
	return nil, errors.New("FILES_BUCKET or FILES_DIR: is required (S3 when deployed; a folder such as ./.files in development)")
}
