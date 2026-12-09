package httpserver

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/health"
)

func newReportingRouter(rec *errreport.Recorder) chi.Router {
	return NewRouter(discardLogger(), stubAuthenticator{}, stubResolver{}, stubHandlers(health.New(discardLogger())),
		Options{Reporter: rec})
}

func TestPanicIsReported(t *testing.T) {
	reports := &errreport.Recorder{}
	r := newReportingRouter(reports)
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("kaboom") })

	get(t, r, "/boom", http.Header{RequestIDHeader: {"req-1"}})

	got := reports.Reports()
	if len(got) != 1 || got[0].Panic != "kaboom" {
		t.Fatalf("reports = %+v, want the panic", got)
	}
	if tags := got[0].Tags; tags.RequestID != "req-1" || tags.Route != "/boom" || tags.Status != http.StatusInternalServerError {
		t.Errorf("tags = %+v, want the request ID, route pattern and 500", tags)
	}
}

func TestServerErrorsAreReportedAndClientErrorsAreNot(t *testing.T) {
	tests := []struct {
		name, path, token string
		wantStatus        int
		wantReport        bool
	}{
		{"tenant lookup fails", "/v1/tenants/" + brokenTenantID.String(), stubToken, http.StatusInternalServerError, true},
		{"authentication fails", "/v1/me", "db-down", http.StatusInternalServerError, true},
		{"identity provider down", "/v1/me", "idp-down", http.StatusServiceUnavailable, false},
		{"bad token", "/v1/me", "nope", http.StatusUnauthorized, false},
		{"unknown tenant", "/v1/tenants/0192f0c4-7d2a-7b1e-9c3f-000000000009", stubToken, http.StatusNotFound, false},
		{"unknown path", "/v1/nothing-here", stubToken, http.StatusNotFound, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reports := &errreport.Recorder{}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, nil)
			req.Header.Set("Authorization", "Bearer "+tt.token)
			rec := httptest.NewRecorder()
			newReportingRouter(reports).ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("GET %s = %d, want %d", tt.path, rec.Code, tt.wantStatus)
			}
			if got := len(reports.Reports()); (got == 1) != tt.wantReport || got > 1 {
				t.Errorf("reports = %+v, want reported: %v", reports.Reports(), tt.wantReport)
			}
		})
	}
}

func TestReportedTenantErrorIsTagged(t *testing.T) {
	reports := &errreport.Recorder{}
	get(t, newReportingRouter(reports), "/v1/tenants/"+brokenTenantID.String(), http.Header{RequestIDHeader: {"req-2"}})

	got := reports.Reports()
	if len(got) != 1 || got[0].Err == nil {
		t.Fatalf("reports = %+v, want one error", got)
	}
	want := errreport.Tags{
		RequestID: "req-2", Route: "/v1/tenants/{tenant_id}", Status: http.StatusInternalServerError,
		TenantID: brokenTenantID.String(), UserID: stubUser.ID.String(),
	}
	if got[0].Tags != want {
		t.Errorf("tags = %+v, want %+v", got[0].Tags, want)
	}
}

func TestResponseErrorIsReported(t *testing.T) {
	reports := &errreport.Recorder{}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/things", nil)
	cause := errors.New("pq: connection refused")
	responseError(discardLogger(), reports)(httptest.NewRecorder(), req, cause)

	if got := reports.Reports(); len(got) != 1 || !errors.Is(got[0].Err, cause) {
		t.Errorf("reports = %+v, want the handler's error", got)
	}
}
