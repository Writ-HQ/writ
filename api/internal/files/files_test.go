package files

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	tenantA = uuid.MustParse("0195a1b2-0000-7000-8000-00000000000a")
	tenantB = uuid.MustParse("0195a1b2-0000-7000-8000-00000000000b")
	rowID   = uuid.MustParse("0195a1b2-0000-7000-8000-000000000001")
)

func TestKeys(t *testing.T) {
	if got := ImportKey(tenantA, rowID); got != "tenants/"+tenantA.String()+"/imports/"+rowID.String()+".csv" {
		t.Errorf("ImportKey = %s", got)
	}
	if got := ExportKey(tenantA, rowID); got != "tenants/"+tenantA.String()+"/exports/"+rowID.String()+".csv" {
		t.Errorf("ExportKey = %s", got)
	}
	for _, key := range []string{ImportKey(tenantA, rowID), ExportKey(tenantB, rowID)} {
		if err := checkKey(key); err != nil {
			t.Errorf("checkKey(%s) = %v", key, err)
		}
	}
	if a, b := kindTag(ImportKey(tenantA, rowID)), kindTag(ExportKey(tenantA, rowID)); a != "kind=imports" || b != "kind=exports" {
		t.Errorf("tags = %s, %s", a, b)
	}
	for _, key := range []string{
		"", "tenants/", TenantPrefix(tenantA), ImportsPrefix(tenantA),
		"tenants/" + tenantA.String() + "/other/" + rowID.String() + ".csv",
		"tenants/" + tenantA.String() + "/imports/../exports/" + rowID.String() + ".csv",
		"tenants/" + tenantA.String() + "/imports/" + rowID.String() + ".csv.tmp",
		"/tenants/" + tenantA.String() + "/imports/" + rowID.String() + ".csv",
		strings.ToUpper(ImportKey(tenantA, rowID)),
	} {
		if err := checkKey(key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("checkKey(%q) = %v, want ErrInvalidKey", key, err)
		}
	}
	for _, prefix := range []string{TenantPrefix(tenantA), ImportsPrefix(tenantA), ExportsPrefix(tenantA)} {
		if err := checkPrefix(prefix); err != nil {
			t.Errorf("checkPrefix(%s) = %v", prefix, err)
		}
	}
	// Never everyone's files.
	for _, prefix := range []string{"", "tenants/", "tenants", "tenants/" + tenantA.String(), ImportKey(tenantA, rowID)} {
		if err := checkPrefix(prefix); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("checkPrefix(%q) = %v, want ErrInvalidKey", prefix, err)
		}
	}
}

func TestDir(t *testing.T) {
	ctx := t.Context()
	folder := t.TempDir()
	d, err := NewDir(filepath.Join(folder, "files"))
	if err != nil {
		t.Fatal(err)
	}
	importA, exportA, importB := ImportKey(tenantA, rowID), ExportKey(tenantA, rowID), ImportKey(tenantB, rowID)
	if _, err := d.Get(ctx, importA); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get before Put = %v, want ErrNotFound", err)
	}
	for _, key := range []string{importA, exportA, importB} {
		if err := d.Put(ctx, key, []byte("first\nAlex\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Put(ctx, importA, []byte("first\nSam\n")); err != nil {
		t.Fatal(err)
	}
	if got, err := d.Get(ctx, importA); err != nil || string(got) != "first\nSam\n" {
		t.Errorf("Get = %q, %v", got, err)
	}
	// Only the owner reads the files.
	info, err := os.Stat(filepath.Join(folder, "files", importA))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
	if url, err := d.DownloadURL(ctx, importA, "writ-people-2026-12-02.csv", time.Minute); err != nil || url != "" {
		t.Errorf("DownloadURL = %q, %v; want none", url, err)
	}
	// Keys outside a tenant's folders are refused.
	if err := d.Put(ctx, "../outside.csv", []byte("x")); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("Put outside = %v", err)
	}
	if _, err := d.DeletePrefix(ctx, "tenants/"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("DeletePrefix of everything = %v", err)
	}

	// Deleting a tenant's folder leaves the other tenant's files.
	n, err := d.DeletePrefix(ctx, ImportsPrefix(tenantA))
	if err != nil || n != 1 {
		t.Errorf("DeletePrefix = %d, %v", n, err)
	}
	if _, err := d.Get(ctx, importA); !errors.Is(err, ErrNotFound) {
		t.Errorf("tenant a's import: %v", err)
	}
	for _, key := range []string{exportA, importB} {
		if _, err := d.Get(ctx, key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
	if n, err := d.DeletePrefix(ctx, ExportsPrefix(uuid.New())); err != nil || n != 0 {
		t.Errorf("DeletePrefix of a tenant with no files = %d, %v", n, err)
	}
	// Deleting is idempotent.
	if err := d.Delete(ctx, exportA, exportA, importA); err != nil {
		t.Errorf("Delete = %v", err)
	}
	if _, err := d.Get(ctx, exportA); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted export: %v", err)
	}
}

func TestLoadConfig(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, on, err := LoadConfig(env(nil)); on || err != nil {
		t.Errorf("nothing set = %v, %v", on, err)
	}
	cfg, on, err := LoadConfig(env(map[string]string{"FILES_BUCKET": "writ-staging-files"}))
	if !on || err != nil || cfg.Region != "ca-central-1" {
		t.Errorf("bucket = %+v, %v, %v", cfg, on, err)
	}
	for name, m := range map[string]map[string]string{
		"FILES_REGION": {"FILES_BUCKET": "writ-staging-files", "FILES_REGION": "us-east-1"},
		"FILES_BUCKET": {"FILES_BUCKET": "Not A Bucket"},
	} {
		if _, _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%v = %v, want an error naming %s", m, err, name)
		}
	}
	if _, _, err := LoadConfig(env(map[string]string{"FILES_REGION": "ca-west-1"})); err == nil {
		t.Error("a region with no bucket passed")
	}
}

func TestFromEnv(t *testing.T) {
	dir := t.TempDir()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, err := FromEnv(t.Context(), env(nil)); err == nil || !strings.Contains(err.Error(), "FILES_DIR") {
		t.Errorf("nothing set = %v", err)
	}
	if _, err := FromEnv(t.Context(), env(map[string]string{"FILES_BUCKET": "writ-staging-files", "FILES_DIR": dir})); err == nil {
		t.Error("both set passed")
	}
	if s, err := FromEnv(t.Context(), env(map[string]string{"FILES_DIR": dir})); err != nil {
		t.Errorf("FILES_DIR = %v", err)
	} else if _, ok := s.(*Dir); !ok {
		t.Errorf("FILES_DIR gave %T", s)
	}
}

// TestS3DownloadURL signs a link offline: no request is sent.
func TestS3DownloadURL(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAEXAMPLEEXAMPLE00")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "fictional-secret-for-tests-only")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "none"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "none"))
	s, err := NewS3(t.Context(), Config{Bucket: "writ-staging-files", Region: "ca-central-1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	key := ExportKey(tenantA, rowID)
	link, err := s.DownloadURL(t.Context(), key, "writ-people-2026-12-02.csv", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "https" || !strings.HasPrefix(u.Host, "writ-staging-files.s3.ca-central-1.") || u.Path != "/"+key ||
		q.Get("X-Amz-Expires") != "300" || q.Get("X-Amz-Signature") == "" ||
		q.Get("response-content-disposition") != `attachment; filename="writ-people-2026-12-02.csv"` ||
		q.Get("response-cache-control") != "no-store" {
		t.Errorf("link = %s", link)
	}
	// A name that could break the header is refused, as is a key outside
	// a tenant's folders.
	if _, err := s.DownloadURL(t.Context(), key, `a"; b.csv`, time.Minute); err == nil {
		t.Error("a bad file name passed")
	}
	if _, err := s.DownloadURL(t.Context(), "tenants/x.csv", "a.csv", time.Minute); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("a bad key = %v", err)
	}
	// A picture's link shows it, as a JPEG, rather than downloading it.
	media := MediaKey(tenantA, rowID)
	link, err = s.DownloadURL(t.Context(), media, "", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if u, err = url.Parse(link); err != nil {
		t.Fatal(err)
	}
	q = u.Query()
	if u.Path != "/"+media || q.Get("X-Amz-Expires") != "900" || q.Has("response-content-disposition") ||
		q.Get("response-content-type") != "image/jpeg" || q.Get("response-cache-control") != "no-store" {
		t.Errorf("picture link = %s", link)
	}
}

func TestMediaKeys(t *testing.T) {
	key := MediaKey(tenantA, rowID)
	if key != "tenants/"+tenantA.String()+"/media/"+rowID.String()+".jpg" {
		t.Errorf("MediaKey = %s", key)
	}
	if err := checkKey(key); err != nil {
		t.Errorf("checkKey(%s) = %v", key, err)
	}
	if kindTag(key) != "kind=media" || contentType(key) != "image/jpeg" || contentType(ImportKey(tenantA, rowID)) != "text/csv; charset=utf-8" {
		t.Errorf("tag %s, type %s", kindTag(key), contentType(key))
	}
	if err := checkPrefix(MediaPrefix(tenantA)); err != nil {
		t.Errorf("checkPrefix(media) = %v", err)
	}
	for _, bad := range []string{
		"tenants/" + tenantA.String() + "/media/" + rowID.String() + ".png",
		"tenants/" + tenantA.String() + "/media/" + rowID.String() + ".csv",
		"tenants/" + tenantA.String() + "/imports/" + rowID.String() + ".jpg",
		"tenants/" + tenantA.String() + "/media/" + rowID.String() + ".jpg.tmp",
	} {
		if err := checkKey(bad); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("checkKey(%q) = %v, want ErrInvalidKey", bad, err)
		}
	}
}

func TestDocumentKeys(t *testing.T) {
	caseID := uuid.MustParse("0195a1b2-0000-7000-8000-0000000000c1")
	want := map[string]string{"application/pdf": ".pdf", "image/jpeg": ".jpg", "image/png": ".png", "image/heic": ".heic"}
	for ct, ext := range want {
		key, err := DocumentKey(tenantA, caseID, rowID, ct)
		if err != nil || key != "tenants/"+tenantA.String()+"/cases/"+caseID.String()+"/"+rowID.String()+ext {
			t.Errorf("DocumentKey(%s) = %s, %v", ct, key, err)
			continue
		}
		if err := checkKey(key); err != nil {
			t.Errorf("checkKey(%s) = %v", key, err)
		}
		if kindTag(key) != "kind=cases" || contentType(key) != ct {
			t.Errorf("%s: tag %s, type %s", key, kindTag(key), contentType(key))
		}
		if got, ok := TenantOfKey(key); !ok || got != tenantA {
			t.Errorf("TenantOfKey(%s) = %s, %v", key, got, ok)
		}
	}
	if _, err := DocumentKey(tenantA, caseID, rowID, "text/html"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("DocumentKey(text/html) = %v", err)
	}
	if err := checkPrefix(CasesPrefix(tenantA)); err != nil {
		t.Errorf("checkPrefix(cases) = %v", err)
	}
	for _, bad := range []string{
		"tenants/" + tenantA.String() + "/cases/" + rowID.String() + ".pdf",
		"tenants/" + tenantA.String() + "/cases/" + caseID.String() + "/" + rowID.String() + ".exe",
		"tenants/" + tenantA.String() + "/cases/" + caseID.String() + "/../" + rowID.String() + ".pdf",
		"tenants/" + tenantA.String() + "/cases/x/" + rowID.String() + ".pdf",
		"tenants/" + tenantA.String() + "/media/" + caseID.String() + "/" + rowID.String() + ".pdf",
	} {
		if err := checkKey(bad); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("checkKey(%q) = %v, want ErrInvalidKey", bad, err)
		}
		if _, ok := TenantOfKey(bad); ok {
			t.Errorf("TenantOfKey(%q) is a tenant's", bad)
		}
	}
	if _, ok := TenantOfKey("malware-protection-resource-validation-object"); ok {
		t.Error("GuardDuty's validation object is a tenant's")
	}
}

func TestMailKeys(t *testing.T) {
	key := MailKey(tenantA, rowID)
	if key != "tenants/"+tenantA.String()+"/mail/"+rowID.String()+".eml" || checkKey(key) != nil ||
		kindTag(key) != "kind=mail" || contentType(key) != "message/rfc822" {
		t.Errorf("MailKey = %s", key)
	}
	if got, ok := TenantOfKey(key); !ok || got != tenantA {
		t.Errorf("TenantOfKey(%s) = %s", key, got)
	}
	if err := checkKey("tenants/" + tenantA.String() + "/mail/" + rowID.String() + ".pdf"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("a mail key with another extension = %v", err)
	}
}
