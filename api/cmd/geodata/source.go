package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

// maxDownload bounds a file read from an address. The largest province's
// addresses (Ontario) are about 160 MB zipped.
const maxDownload = 1 << 30

// open reads -file: a path on this machine, or an https address, which
// lets the one-off task in AWS read a source's own download or a
// presigned link to a converted file (docs/runbooks/geodata.md). A .zip,
// as Statistics Canada publishes the addresses, is read whole into memory
// and the largest .csv, .geojsonseq or .geojson file in it is returned.
func open(ctx context.Context, file string, client *http.Client) (io.ReadCloser, error) {
	name := file
	var body io.ReadCloser
	if strings.Contains(file, "://") {
		u, err := url.Parse(file)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, errors.New("-file: an address must be https")
		}
		name = u.Path
		if body, err = download(ctx, u, client); err != nil {
			return nil, err
		}
	} else {
		f, err := os.Open(file) //nolint:gosec // the operator names the file
		if err != nil {
			return nil, err
		}
		body = f
	}
	if !strings.EqualFold(path.Ext(name), ".zip") {
		return body, nil
	}
	defer body.Close() //nolint:errcheck // read only
	data, err := io.ReadAll(io.LimitReader(body, maxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("reading the zip: %w", err)
	}
	if len(data) > maxDownload {
		return nil, errors.New("the zip is larger than 1 GiB")
	}
	return largestData(data)
}

func download(ctx context.Context, u *url.URL, client *http.Client) (io.ReadCloser, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	// Some publishers refuse a request without a browser-like agent.
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; writ-geodata)")
	res, err := client.Do(req)
	if err != nil {
		// The address may be a presigned link: never print it, only the
		// cause *url.Error wraps.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("downloading from %s: %w", u.Host, err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("downloading from %s: status %d", u.Host, res.StatusCode)
	}
	return res.Body, nil
}

// largestData is the largest data file in a zip, uncompressed as it is read.
func largestData(data []byte) (io.ReadCloser, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("reading the zip: %w", err)
	}
	var best *zip.File
	for _, f := range zr.File {
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".csv", ".geojsonseq", ".geojson":
			if best == nil || f.UncompressedSize64 > best.UncompressedSize64 {
				best = f
			}
		}
	}
	if best == nil {
		return nil, errors.New("the zip holds no .csv, .geojsonseq or .geojson file")
	}
	return best.Open()
}
