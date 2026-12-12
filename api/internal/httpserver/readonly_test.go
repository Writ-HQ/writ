package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestRefusedReadOnly(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	ended, later := now.Add(-time.Second), now.Add(time.Hour)
	var (
		readOnly = tenants.Tenant{Billing: tenants.Billing{Status: tenants.BillingTrial, TrialEndsAt: &ended}}
		onTrial  = tenants.Tenant{Billing: tenants.Billing{Status: tenants.BillingTrial, TrialEndsAt: &later}}
		endsNow  = tenants.Tenant{Billing: tenants.Billing{Status: tenants.BillingTrial, TrialEndsAt: &now}}
		comped   = tenants.Tenant{Billing: tenants.Billing{Status: tenants.BillingComped}}
		// suspended is refused with its own code, whatever it pays.
		suspended = tenants.Tenant{Billing: tenants.Billing{Status: tenants.BillingComped, SuspendedAt: &ended}}
	)
	for _, c := range []struct {
		name, method, operation string
		tenant                  tenants.Tenant
		refused                 bool
	}{
		{"a change after the trial", http.MethodPost, "POST /v1/tenants/{tenant_id}/people", readOnly, true},
		{"a change the moment it ends", http.MethodPatch, "PATCH /v1/tenants/{tenant_id}", endsNow, true},
		{"a deletion after the trial", http.MethodDelete, "DELETE /v1/tenants/{tenant_id}/people/{person_id}", readOnly, true},
		{"a read after the trial", http.MethodGet, "GET /v1/tenants/{tenant_id}/people", readOnly, false},
		{"a search after the trial", http.MethodPost, "POST /v1/tenants/{tenant_id}/people/search", readOnly, false},
		{"an export after the trial", http.MethodPost, "POST /v1/tenants/{tenant_id}/exports", readOnly, false},
		{"leaving after the trial", http.MethodDelete, "DELETE /v1/tenants/{tenant_id}/members/{member_id}", readOnly, false},
		{"a change during the trial", http.MethodPost, "POST /v1/tenants/{tenant_id}/people", onTrial, false},
		{"a change when comped", http.MethodPost, "POST /v1/tenants/{tenant_id}/people", comped, false},
		{"a change when suspended", http.MethodPost, "POST /v1/tenants/{tenant_id}/people", suspended, true},
		{"a read when suspended", http.MethodGet, "GET /v1/tenants/{tenant_id}/people", suspended, false},
		{"an export when suspended", http.MethodPost, "POST /v1/tenants/{tenant_id}/exports", suspended, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(t.Context(), c.method, "/", nil)
			if got := refusedReadOnly(rec, r, c.operation, c.tenant, now); got != c.refused {
				t.Fatalf("refused = %v, want %v", got, c.refused)
			}
			if !c.refused {
				if rec.Body.Len() != 0 {
					t.Errorf("wrote %s for an operation that goes ahead", rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusForbidden {
				t.Errorf("status = %d, want 403", rec.Code)
			}
			var body oapi.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			want := oapi.ErrorCodeWorkspaceReadOnly
			if c.tenant.Billing.Suspended() {
				want = oapi.ErrorCodeWorkspaceSuspended
			}
			if body.Code != want {
				t.Errorf("code = %s, want %s", body.Code, want)
			}
		})
	}
}

// Each operation a read-only workspace may still call is a tenant-scoped
// operation in the spec, and not a GET, which is always allowed.
func TestReadOnlyAllowedAreOperations(t *testing.T) {
	spec, err := os.ReadFile("../../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var (
		ops        = map[string]bool{}
		path       string
		inPaths    bool
		pathLine   = regexp.MustCompile(`^  (/\S*):$`)
		methodLine = regexp.MustCompile(`^    (get|put|post|delete|patch):$`)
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
			ops[strings.ToUpper(methodLine.FindStringSubmatch(line)[1])+" "+path] = true
		}
	}
	for op := range readOnlyAllowed {
		if !ops[op] {
			t.Errorf("%s is not an operation in the spec", op)
		}
		if !strings.Contains(op, "{tenant_id}") || strings.HasPrefix(op, "GET ") {
			t.Errorf("%s must be tenant-scoped and not a GET", op)
		}
	}
}
