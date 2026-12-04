package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// DefaultRegion is where files are kept: data stays in Canada.
const DefaultRegion = "ca-central-1"

// Config is how to reach the bucket, from the environment.
type Config struct {
	// Bucket is the S3 bucket (FILES_BUCKET). It is private, encrypted,
	// and keeps no versions, so a deleted file is gone (decision 0032).
	Bucket string
	// Region is the bucket's region (FILES_REGION, default ca-central-1).
	// Only Canadian regions are accepted.
	Region string
}

var (
	regionPattern = regexp.MustCompile(`^ca-[a-z]+-[0-9]$`)
	bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

// LoadConfig reads FILES_BUCKET and FILES_REGION. on is false when
// FILES_BUCKET is not set; FILES_REGION alone is then an error.
func LoadConfig(getenv func(string) string) (cfg Config, on bool, err error) {
	cfg = Config{Bucket: strings.TrimSpace(getenv("FILES_BUCKET")), Region: strings.TrimSpace(getenv("FILES_REGION"))}
	if cfg.Bucket == "" {
		if cfg.Region != "" {
			return Config{}, false, errors.New("FILES_REGION: is set without FILES_BUCKET")
		}
		return Config{}, false, nil
	}
	if cfg.Region == "" {
		cfg.Region = DefaultRegion
	}
	var errs []error
	if !bucketPattern.MatchString(cfg.Bucket) {
		errs = append(errs, fmt.Errorf("FILES_BUCKET: %q is not an S3 bucket name", cfg.Bucket))
	}
	if !regionPattern.MatchString(cfg.Region) {
		errs = append(errs, fmt.Errorf("FILES_REGION: %q is not a Canadian AWS region such as ca-central-1", cfg.Region))
	}
	if len(errs) > 0 {
		return Config{}, false, errors.Join(errs...)
	}
	return cfg, true, nil
}

// S3 keeps files in a bucket. Credentials come from the standard AWS
// chain: the task role when deployed.
type S3 struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// NewS3 connects to the bucket in cfg. endpoint is empty for AWS; tests
// give an S3-compatible server's address (path-style).
func NewS3(ctx context.Context, cfg Config, endpoint string) (*S3, error) {
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(cfg.Region))
	if err != nil {
		return nil, fmt.Errorf("files: loading AWS settings: %w", err)
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		}
	})
	return &S3{client: client, presign: s3.NewPresignClient(client), bucket: cfg.Bucket}, nil
}

// Put writes a file, tagged with its kind.
func (s *S3) Put(ctx context.Context, key string, data []byte) error {
	if err := checkKey(key); err != nil {
		return err
	}
	// The bucket encrypts by default; the API and the worker may write
	// only under tenants/ (Terraform). The tag lets the bucket's lifecycle
	// rules remove each kind on its own clock, whatever the tenant.
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: &key, Body: bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data))), ContentType: aws.String("text/csv; charset=utf-8"),
		Tagging: aws.String(kindTag(key)),
	})
	if err != nil {
		return fmt.Errorf("files: writing %s: %w", key, err)
	}
	return nil
}

// kindTag is the object tag naming a key's kind: kind=imports or
// kind=exports. The key has been checked.
func kindTag(key string) string {
	return "kind=" + strings.Split(key, "/")[2]
}

// Get reads a file; ErrNotFound if there is none.
func (s *S3) Get(ctx context.Context, key string) ([]byte, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("files: reading %s: %w", key, err)
	}
	defer func() { _ = out.Body.Close() }()
	return io.ReadAll(out.Body)
}

// Delete removes files; a key with no file is not an error.
func (s *S3) Delete(ctx context.Context, keys ...string) error {
	for _, key := range keys {
		if err := checkKey(key); err != nil {
			return err
		}
	}
	return s.deleteKeys(ctx, keys)
}

// deleteKeys removes keys a thousand at a time, S3's limit.
func (s *S3) deleteKeys(ctx context.Context, keys []string) error {
	for len(keys) > 0 {
		n := min(len(keys), 1000)
		ids := make([]types.ObjectIdentifier, n)
		for i, k := range keys[:n] {
			ids[i] = types.ObjectIdentifier{Key: aws.String(k)}
		}
		out, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: &s.bucket, Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return fmt.Errorf("files: deleting: %w", err)
		}
		if len(out.Errors) > 0 {
			e := out.Errors[0]
			return fmt.Errorf("files: deleting %s: %s", aws.ToString(e.Key), aws.ToString(e.Code))
		}
		keys = keys[n:]
	}
	return nil
}

// DeletePrefix lists and removes every file under a tenant's prefix or
// folder.
func (s *S3) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	if err := checkPrefix(prefix); err != nil {
		return 0, err
	}
	var keys []string
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: &prefix})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return 0, fmt.Errorf("files: listing %s: %w", prefix, err)
		}
		for _, o := range page.Contents {
			keys = append(keys, aws.ToString(o.Key))
		}
	}
	return len(keys), s.deleteKeys(ctx, keys)
}

// DownloadURL presigns a GET that names the download. The link carries a
// signature by the API's role, good until ttl passes; anyone holding it
// can download the file until then, so ttl is short (minutes).
func (s *S3) DownloadURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	if !fileNamePattern.MatchString(filename) {
		return "", fmt.Errorf("files: invalid file name %q", filename)
	}
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket, Key: &key,
		ResponseContentDisposition: aws.String(`attachment; filename="` + filename + `"`),
		ResponseContentType:        aws.String("text/csv; charset=utf-8"),
		ResponseCacheControl:       aws.String("no-store"),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("files: signing a link to %s: %w", key, err)
	}
	return req.URL, nil
}
