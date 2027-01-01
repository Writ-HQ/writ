package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/health"
)

// adminOperations reads the admin panel's operations from the spec.
func adminOperations(t *testing.T) [][2]string {
	t.Helper()
	spec, err := os.ReadFile("../../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pathLine := regexp.MustCompile(`^  (/\S*):$`)
	methodLine := regexp.MustCompile(`^    (get|put|post|delete|patch):$`)
	param := regexp.MustCompile(`\{[^}]+\}`)
	var ops [][2]string
	path := ""
	for _, line := range strings.Split(string(spec), "\n") {
		if m := pathLine.FindStringSubmatch(line); m != nil {
			path = m[1]
		} else if m := methodLine.FindStringSubmatch(line); m != nil && strings.HasPrefix(path, adminPrefix) {
			ops = append(ops, [2]string{strings.ToUpper(m[1]), param.ReplaceAllString(path, uuid.NewString())})
		}
	}
	return ops
}

func TestEveryAdminOperationRefusesOtherUsers(t *testing.T) {
	r := newTestRouter(discardLogger(), health.New(discardLogger()))
	ops := adminOperations(t)
	if len(ops) < 30 {
		t.Fatalf("found %d admin operations in the spec, want at least 30", len(ops))
	}
	for _, op := range ops {
		rec := request(t, r, op[0], op[1], "Bearer "+stubToken)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s by someone who is not an admin = %d, want 403", op[0], op[1], rec.Code)
			continue
		}
		if body := decodeError(t, rec); body.Code != apierror.PermissionDenied {
			t.Errorf("%s %s: code = %q, want permission_denied", op[0], op[1], body.Code)
		}
		if rec := request(t, r, op[0], op[1], ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without signing in = %d, want 401", op[0], op[1], rec.Code)
		}
	}
}

func TestRequirePlatformAdmin(t *testing.T) {
	h := RequirePlatformAdmin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	admin := auth.ContextWithUser(t.Context(), auth.User{PlatformAdmin: true})
	member := auth.ContextWithUser(t.Context(), auth.User{})
	for _, tt := range []struct {
		name   string
		ctx    context.Context
		path   string
		status int
	}{
		{"an admin", admin, "/v1/admin/overview", http.StatusOK},
		{"anyone else", member, "/v1/admin/overview", http.StatusForbidden},
		{"nobody", t.Context(), "/v1/admin/overview", http.StatusForbidden},
		{"anyone else, elsewhere", member, "/v1/me", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(tt.ctx, http.MethodGet, tt.path, nil))
		if rec.Code != tt.status {
			t.Errorf("%s = %d, want %d", tt.name, rec.Code, tt.status)
		}
	}
}
