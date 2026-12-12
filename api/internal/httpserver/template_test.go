package httpserver

import (
	"strings"
	"testing"
)

func TestMatchesTemplate(t *testing.T) {
	templates := [][]string{strings.Split("GET /v1/map-tiles/{z}/{x}/{y}", "/")}
	for endpoint, want := range map[string]bool{
		"GET /v1/map-tiles/3/2/1":    true,
		"GET /v1/map-tiles/3/2":      false,
		"GET /v1/map-tiles/3/2/1/0":  false,
		"GET /v1/map-tiles//2/1":     false,
		"POST /v1/map-tiles/3/2/1":   false,
		"GET /v1/map-tile/3/2/1":     false,
		"GET /v1/tenants/x/riding/1": false,
	} {
		if got := matchesTemplate(templates, endpoint); got != want {
			t.Errorf("%s: %v, want %v", endpoint, got, want)
		}
	}
}
