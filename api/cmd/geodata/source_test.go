package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipped is a zip of the given files.
func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func read(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	defer rc.Close() //nolint:errcheck // test
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// As Statistics Canada publishes them: a zip with the addresses and a
// small notice beside them.
var oda = map[string]string{
	"ODA_PE_v1.csv": "latitude,longitude\n46.2,-63.1\n46.3,-63.2\n",
	"README.txt":    "fictional notice",
	"notes.csv":     "a,b\n",
}

func TestOpenReadsAPathAndTheLargestFileInAZip(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "fed.geojsonseq")
	if err := os.WriteFile(plain, []byte(`{"type":"Feature"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, err := open(t.Context(), plain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, rc); !strings.HasPrefix(got, `{"type"`) {
		t.Errorf("plain file = %q", got)
	}

	z := filepath.Join(dir, "ODA_PE_v1.zip")
	if err := os.WriteFile(z, zipped(t, oda), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, err = open(t.Context(), z, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, rc); got != oda["ODA_PE_v1.csv"] {
		t.Errorf("zip = %q, want the addresses", got)
	}

	empty := filepath.Join(dir, "empty.zip")
	if err := os.WriteFile(empty, zipped(t, map[string]string{"README.txt": "x"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := open(t.Context(), empty, nil); err == nil {
		t.Error("a zip without data opened")
	}
}

func TestOpenDownloadsOverHTTPSOnly(t *testing.T) {
	body := zipped(t, oda)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pub/ODA_PE_v1.zip":
			_, _ = w.Write(body)
		case "/fsa.geojsonseq":
			_, _ = io.WriteString(w, `{"type":"Feature"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rc, err := open(t.Context(), srv.URL+"/pub/ODA_PE_v1.zip", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, rc); got != oda["ODA_PE_v1.csv"] {
		t.Errorf("downloaded zip = %q", got)
	}
	// A presigned link: the query is not part of the name.
	rc, err = open(t.Context(), srv.URL+"/fsa.geojsonseq?X-Amz-Signature=fictional", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, rc); got != `{"type":"Feature"}` {
		t.Errorf("downloaded file = %q", got)
	}

	_, err = open(t.Context(), srv.URL+"/missing.zip?X-Amz-Signature=secret-part", srv.Client())
	if err == nil || !strings.Contains(err.Error(), "status 404") {
		t.Fatalf("missing file: err = %v", err)
	}
	if strings.Contains(err.Error(), "secret-part") {
		t.Error("the error names the link's query")
	}
	for _, refused := range []string{"http://example.test/ODA_PE_v1.zip", "ftp://example.test/a.csv", "https:///a.csv"} {
		if _, err := open(t.Context(), refused, srv.Client()); err == nil {
			t.Errorf("%s: opened", refused)
		}
	}
}

func TestParseListAndRemove(t *testing.T) {
	if c, err := parse([]string{"list"}); err != nil || c.kind != "list" {
		t.Errorf("list: %+v, %v", c, err)
	}
	id := "01a27f9a-369b-7fbd-a51c-ef6e45f85093"
	if c, err := parse([]string{"remove", "-data-set", id}); err != nil || c.dataSet != id {
		t.Errorf("remove: %+v, %v", c, err)
	}
	for _, bad := range [][]string{{"list", "extra"}, {"remove"}, {"remove", "-data-set", "not-an-id"}, {"remove", "-data-set", id, "extra"}} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%v: parsed", bad)
		}
	}
}
