package contacts

import (
	"os"
	"strings"
	"testing"
)

// The map counts whom a list holds only while its queries match people
// exactly as ListPeople does: they repeat ListPeople's list filter block,
// and this keeps the copies equal (decision 0075).
func TestMapQueriesRepeatTheListFilter(t *testing.T) {
	const begin, end = "-- list filter: begin", "-- list filter: end"
	blocks := func(file string) []string {
		raw, err := os.ReadFile(file) //nolint:gosec // the package's own query files, named by the test
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		rest := string(raw)
		for {
			i := strings.Index(rest, begin)
			if i < 0 {
				return out
			}
			j := strings.Index(rest[i:], end)
			if j < 0 {
				t.Fatalf("%s: %q without %q", file, begin, end)
			}
			out = append(out, rest[i:i+j])
			rest = rest[i+j+len(end):]
		}
	}
	list := blocks("queries/people.sql")
	if len(list) != 1 {
		t.Fatalf("people.sql has %d list filter blocks, want 1 (ListPeople's)", len(list))
	}
	if !strings.Contains(list[0], "has_phone") || !strings.Contains(list[0], "district_id") {
		t.Fatalf("ListPeople's block lacks filters it should hold:\n%s", list[0])
	}
	copies := blocks("queries/map.sql")
	if len(copies) != 2 {
		t.Fatalf("map.sql has %d list filter blocks, want 2", len(copies))
	}
	for i, c := range copies {
		if strings.TrimSpace(c) != strings.TrimSpace(list[0]) {
			t.Errorf("map.sql's block %d differs from ListPeople's: copy ListPeople's block into it", i+1)
		}
	}
}
