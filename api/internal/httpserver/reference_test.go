package httpserver

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/health"
)

// The public reference needs no token, even a bad one, and lists exactly
// the operations a key is let through to.
func TestPublicReference(t *testing.T) {
	r := newTestRouter(discardLogger(), health.New(discardLogger()))

	for _, authorization := range [][]string{nil, {"Bearer not-a-token"}} {
		rec := request(t, r, http.MethodGet, "/v1/openapi.json", authorization...)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("Content-Type = %q", ct)
		}
		var doc struct {
			OpenAPI string                                `json:"openapi"`
			Paths   map[string]map[string]json.RawMessage `json:"paths"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.OpenAPI != "3.1.0" {
			t.Errorf("openapi = %q", doc.OpenAPI)
		}
		var listed []string
		for path, item := range doc.Paths {
			for method := range item {
				if method != "parameters" {
					listed = append(listed, strings.ToUpper(method)+" "+path)
				}
			}
		}
		slices.Sort(listed)
		if want := slices.Sorted(maps.Keys(apiKeyOperations)); !slices.Equal(listed, want) {
			t.Errorf("the reference lists %v, keys may call %v", listed, want)
		}
	}
}
