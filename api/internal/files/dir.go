package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
)

// Dir keeps files in a folder (FILES_DIR), for development and tests
// only: a deployed environment uses S3. Files are readable by their owner
// only. It has no download links, so downloads are sent by the API.
type Dir struct {
	root *os.Root
}

// NewDir opens dir, creating it if needed.
func NewDir(dir string) (*Dir, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("files: creating %s: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("files: opening %s: %w", dir, err)
	}
	return &Dir{root: root}, nil
}

// Put writes the file whole, through a temporary file and a rename, so a
// reader never sees half of it.
func (d *Dir) Put(_ context.Context, key string, data []byte) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if err := d.root.MkdirAll(path.Dir(key), 0o700); err != nil {
		return err
	}
	tmp := key + ".tmp"
	if err := d.root.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return d.root.Rename(tmp, key)
}

// Get reads a file; ErrNotFound if there is none.
func (d *Dir) Get(_ context.Context, key string) ([]byte, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	data, err := d.root.ReadFile(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// Delete removes files; a key with no file is not an error.
func (d *Dir) Delete(_ context.Context, keys ...string) error {
	for _, key := range keys {
		if err := checkKey(key); err != nil {
			return err
		}
		if err := d.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// DeletePrefix removes every file under a tenant's prefix or folder.
func (d *Dir) DeletePrefix(_ context.Context, prefix string) (int, error) {
	if err := checkPrefix(prefix); err != nil {
		return 0, err
	}
	n := 0
	err := fs.WalkDir(d.root.FS(), strings.TrimSuffix(path.Dir(prefix+"x"), "/"), func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}
		if err != nil || e.IsDir() || !strings.HasPrefix(p, prefix) {
			return err
		}
		if err := d.root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		n++
		return nil
	})
	return n, err
}

// DownloadURL has no links to give.
func (d *Dir) DownloadURL(_ context.Context, key, filename string, _ time.Duration) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	if !fileNamePattern.MatchString(filename) {
		return "", fmt.Errorf("files: invalid file name %q", filename)
	}
	return "", nil
}
