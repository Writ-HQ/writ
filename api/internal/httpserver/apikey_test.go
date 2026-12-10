package httpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/health"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// stubKeys knows a staff key and a volunteer key for the stub tenant, one
// for another tenant, and one whose maker is disabled.
type stubKeys struct{}

var otherTenantID = uuid.MustParse("0192f0c4-7d2a-7b1e-9c3f-00000000ffff")

func (stubKeys) Authenticate(_ context.Context, token string) (auth.User, auth.APIKey, error) {
	switch token {
	case "writ_staff":
		return stubUser, auth.APIKey{ID: uuid.New(), TenantID: stubTenantID, Role: "staff"}, nil
	case "writ_owner":
		return stubUser, auth.APIKey{ID: uuid.New(), TenantID: stubTenantID, Role: "owner"}, nil
	case "writ_elsewhere":
		return stubUser, auth.APIKey{ID: uuid.New(), TenantID: otherTenantID, Role: "staff"}, nil
	case "writ_disabled":
		return auth.User{}, auth.APIKey{}, auth.ErrAccountDisabled
	default:
		return auth.User{}, auth.APIKey{}, fmt.Errorf("%w: no such key", auth.ErrInvalidToken)
	}
}

func newKeyRouter() http.Handler {
	return NewRouter(discardLogger(), stubAuthenticator{}, stubResolver{}, stubHandlers(health.New(discardLogger())), Options{APIKeys: stubKeys{}})
}

func TestAPIKeyActsAsItsMakerWithTheLowerRole(t *testing.T) {
	r := newKeyRouter()
	for token, want := range map[string]oapi.Role{
		// The maker is an admin of the stub tenant.
		"writ_staff": oapi.RoleStaff,
		// A key never gives more than its maker has.
		"writ_owner": oapi.RoleAdmin,
	} {
		rec := request(t, r, http.MethodGet, "/v1/tenants/"+stubTenantID.String(), "Bearer "+token)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d (%s), want 200", token, rec.Code, rec.Body.String())
		}
		var tenant oapi.Tenant
		if err := json.Unmarshal(rec.Body.Bytes(), &tenant); err != nil {
			t.Fatal(err)
		}
		if tenant.Role != want {
			t.Errorf("%s: role = %s, want %s", token, tenant.Role, want)
		}
	}
}

func TestAPIKeyIsLimitedToItsTenantAndOperations(t *testing.T) {
	r := newKeyRouter()
	unknownPath := request(t, r, http.MethodGet, "/v1/nothing-here", "Bearer "+stubToken)

	// Another tenant looks like an unknown path, even one its maker is in.
	rec := request(t, r, http.MethodGet, "/v1/tenants/"+stubTenantID.String(), "Bearer writ_elsewhere")
	if rec.Code != http.StatusNotFound || rec.Body.String() != unknownPath.Body.String() {
		t.Errorf("another tenant = %d %s, want exactly %s", rec.Code, rec.Body.String(), unknownPath.Body.String())
	}
	// An operation keys may not call is refused, tenant-scoped or not.
	for _, call := range []struct{ method, path string }{
		{http.MethodPatch, "/v1/tenants/" + stubTenantID.String()},
		{http.MethodGet, "/v1/me"},
		{http.MethodGet, "/v1/tenants"},
	} {
		rec := request(t, r, call.method, call.path, "Bearer writ_staff")
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", call.method, call.path, rec.Code)
			continue
		}
		if body := decodeError(t, rec); body.Code != apierror.PermissionDenied {
			t.Errorf("%s %s: code = %s", call.method, call.path, body.Code)
		}
	}
}

func TestAPIKeyRefusals(t *testing.T) {
	r := newKeyRouter()
	for token, code := range map[string]apierror.Code{
		"writ_nothing":  apierror.Unauthenticated,
		"writ_disabled": apierror.AccountDisabled,
	} {
		rec := request(t, r, http.MethodGet, "/v1/tenants/"+stubTenantID.String(), "Bearer "+token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401", token, rec.Code)
		}
		if body := decodeError(t, rec); body.Code != code {
			t.Errorf("%s: code = %s, want %s", token, body.Code, code)
		}
	}
	// Without keys configured, a key is just a token the provider refuses.
	plain := NewRouter(discardLogger(), stubAuthenticator{}, stubResolver{}, stubHandlers(health.New(discardLogger())), Options{})
	if rec := request(t, plain, http.MethodGet, "/v1/tenants/"+stubTenantID.String(), "Bearer writ_staff"); rec.Code != http.StatusUnauthorized {
		t.Errorf("a key with no key service = %d, want 401", rec.Code)
	}
}

// apiKeyOperations must be exactly the operations the spec marks with
// `x-writ-api-key: true`, and each must be tenant-scoped.
func TestAPIKeyOperationsMatchTheSpec(t *testing.T) {
	spec, err := os.ReadFile("../../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var (
		marked       = map[string]bool{}
		path, method string
		pathLine     = regexp.MustCompile(`^  (/\S*):$`)
		methodLine   = regexp.MustCompile(`^    (get|put|post|delete|patch|head|options):$`)
		keyLine      = regexp.MustCompile(`^      x-writ-api-key: true$`)
		inPaths      bool
	)
	for _, line := range strings.Split(string(spec), "\n") {
		switch {
		case line == "paths:":
			inPaths = true
		case inPaths && line != "" && !strings.HasPrefix(line, " "):
			inPaths = false
		case !inPaths:
		case pathLine.MatchString(line):
			path = pathLine.FindStringSubmatch(line)[1]
		case methodLine.MatchString(line):
			method = strings.ToUpper(methodLine.FindStringSubmatch(line)[1])
		case keyLine.MatchString(line):
			marked[method+" "+path] = true
		}
	}
	if n := len(regexp.MustCompile(`(?m)^\s+x-writ-api-key:`).FindAll(spec, -1)); n != len(marked) {
		t.Errorf("x-writ-api-key appears %d times, but %d operations carry it", n, len(marked))
	}
	for op := range marked {
		if !strings.Contains(op, "{tenant_id}") {
			t.Errorf("%s is open to API keys but is not tenant-scoped", op)
		}
		// Keys never manage the team, keys, exports or the workspace.
		// Whole path segments: /memberships is not /members.
		for _, segment := range strings.Split(op, "/") {
			for _, never := range []string{"members", "invitations", "api-keys", "exports", "imports", "audit-events", "file"} {
				if segment == never {
					t.Errorf("%s is open to API keys", op)
				}
			}
		}
	}
	if !maps.Equal(marked, apiKeyOperations) {
		t.Errorf("operations marked x-writ-api-key in the spec = %v, apiKeyOperations = %v", marked, apiKeyOperations)
	}
}
