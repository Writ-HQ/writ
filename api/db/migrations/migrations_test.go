package migrations

import (
	"io/fs"
	"strings"
	"testing"
)

// goose splits a migration into statements at semicolons. A function body
// between $$ has semicolons of its own, so it must sit between
// StatementBegin and StatementEnd, or the migration fails, and only a test
// with a database would notice. This one needs none.
func TestDollarQuotedBodiesAreSingleStatements(t *testing.T) {
	files, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no migrations found")
	}
	for _, name := range files {
		raw, err := fs.ReadFile(FS, name)
		if err != nil {
			t.Fatal(err)
		}
		inStatement := false
		for i, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(trimmed, "-- +goose StatementBegin"):
				inStatement = true
			case strings.HasPrefix(trimmed, "-- +goose StatementEnd"):
				inStatement = false
			case strings.HasPrefix(trimmed, "--"):
			case strings.Contains(line, "$$") && !inStatement:
				t.Errorf("%s:%d: $$ outside StatementBegin and StatementEnd", name, i+1)
			}
		}
	}
}
