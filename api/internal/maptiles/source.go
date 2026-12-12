package maptiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// File reads the basemap from a file on disk: development, with a small
// extract of one city.
type File struct {
	f *os.File
}

// OpenFile opens a basemap file.
func OpenFile(path string) (*File, error) {
	f, err := os.Open(path) //nolint:gosec // a path the operator configures
	if err != nil {
		return nil, fmt.Errorf("maptiles: %w", err)
	}
	return &File{f: f}, nil
}

// ReadRange reads from the file.
func (s *File) ReadRange(_ context.Context, offset, length uint64) ([]byte, error) {
	if offset > 1<<62 || length > 1<<31 {
		return nil, ErrInvalidFile
	}
	b := make([]byte, length)
	n, err := s.f.ReadAt(b, int64(offset)) //nolint:gosec // bounded above
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return b[:n], nil
}

// S3 reads the basemap from a private bucket, one range at a time.
// Credentials come from the standard AWS chain: the task role when
// deployed.
type S3 struct {
	client      *s3.Client
	bucket, key string
}

// ReadRange reads from the object.
func (s *S3) ReadRange(ctx context.Context, offset, length uint64) ([]byte, error) {
	if length == 0 {
		return nil, nil
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(s.key),
		Range: aws.String(fmt.Sprintf("bytes=%d-%d", offset, offset+length-1)),
	})
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()                                     //nolint:errcheck // read to the end below
	return io.ReadAll(io.LimitReader(out.Body, int64(length))) //nolint:gosec // length is bounded by the reader
}

var (
	regionPattern = regexp.MustCompile(`^ca-[a-z]+-[0-9]$`)
	bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	keyPattern    = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,512}$`)
)

// DefaultKey is the basemap's name in its bucket.
const DefaultKey = "basemap.pmtiles"

// FromEnv returns the basemap the environment names: MAP_TILES_BUCKET
// (with MAP_TILES_KEY and MAP_TILES_REGION) when deployed, or
// MAP_TILES_FILE in development. Neither is no basemap (nil): the map
// still shows people and ridings, on a blank background.
func FromEnv(ctx context.Context, getenv func(string) string) (*Basemap, error) {
	file := strings.TrimSpace(getenv("MAP_TILES_FILE"))
	bucket := strings.TrimSpace(getenv("MAP_TILES_BUCKET"))
	key := strings.TrimSpace(getenv("MAP_TILES_KEY"))
	region := strings.TrimSpace(getenv("MAP_TILES_REGION"))
	switch {
	case file != "" && bucket != "":
		return nil, errors.New("MAP_TILES_FILE and MAP_TILES_BUCKET: set one; MAP_TILES_FILE is for development only")
	case file != "":
		if key != "" || region != "" {
			return nil, errors.New("MAP_TILES_KEY and MAP_TILES_REGION: go with MAP_TILES_BUCKET, not MAP_TILES_FILE")
		}
		src, err := OpenFile(file)
		if err != nil {
			return nil, fmt.Errorf("MAP_TILES_FILE: %w", err)
		}
		return NewBasemap(src), nil
	case bucket == "":
		if key != "" || region != "" {
			return nil, errors.New("MAP_TILES_KEY and MAP_TILES_REGION: are set without MAP_TILES_BUCKET")
		}
		return nil, nil
	}
	if key == "" {
		key = DefaultKey
	}
	if region == "" {
		region = "ca-central-1"
	}
	var errs []error
	if !bucketPattern.MatchString(bucket) {
		errs = append(errs, fmt.Errorf("MAP_TILES_BUCKET: %q is not an S3 bucket name", bucket))
	}
	if !keyPattern.MatchString(key) {
		errs = append(errs, fmt.Errorf("MAP_TILES_KEY: %q is not a key Writ accepts", key))
	}
	if !regionPattern.MatchString(region) {
		errs = append(errs, fmt.Errorf("MAP_TILES_REGION: %q is not a Canadian AWS region such as ca-central-1", region))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("maptiles: AWS configuration: %w", err)
	}
	return NewBasemap(&S3{client: s3.NewFromConfig(cfg), bucket: bucket, key: key}), nil
}

// Basemap opens its file on the first tile asked for, and again after a
// failure, so that the API starts without reaching S3.
type Basemap struct {
	src    Source
	mu     sync.Mutex
	reader *Reader
}

// NewBasemap returns a basemap read from src.
func NewBasemap(src Source) *Basemap { return &Basemap{src: src} }

// Tile returns a tile; see Reader.Tile.
func (b *Basemap) Tile(ctx context.Context, z uint8, x, y uint32) ([]byte, Compression, bool, error) {
	b.mu.Lock()
	r := b.reader
	if r == nil {
		var err error
		if r, err = Open(ctx, b.src); err != nil {
			b.mu.Unlock()
			return nil, 0, false, err
		}
		b.reader = r
	}
	b.mu.Unlock()
	return r.Tile(ctx, z, x, y)
}
