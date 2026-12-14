package config

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestMakefilePassesEnvExample checks that every setting .env.example
// tells a developer to put in .env reaches the API and the worker. Make
// reads .env as its own variables (-include ../.env), and a program it
// runs sees one only when the Makefile exports it or names it on the
// command it runs.
func TestMakefilePassesEnvExample(t *testing.T) {
	example, err := os.ReadFile("../../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	makefile, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}

	// Settings appear in .env.example as NAME=value, or commented out as
	// # NAME=value.
	setting := regexp.MustCompile(`(?m)^(?:#\s?)?([A-Z][A-Z0-9_]+)=`)
	var names []string
	for _, m := range setting.FindAllStringSubmatch(string(example), -1) {
		names = append(names, m[1])
	}
	if len(names) < 10 {
		t.Fatalf("found only %d settings in .env.example; has its form changed?", len(names))
	}

	passed := map[string]bool{}
	for _, line := range strings.Split(string(makefile), "\n") {
		if rest, ok := strings.CutPrefix(line, "export "); ok {
			for _, name := range strings.Fields(rest) {
				passed[name] = true
			}
		}
	}
	// Named on a recipe's command: NAME="$(NAME)".
	for _, m := range regexp.MustCompile(`([A-Z][A-Z0-9_]+)="\$\(([A-Z][A-Z0-9_]+)\)"`).FindAllStringSubmatch(string(makefile), -1) {
		if m[1] == m[2] {
			passed[m[1]] = true
		}
	}

	for _, name := range names {
		if !passed[name] {
			t.Errorf("%s is in .env.example but api/Makefile does not pass it on: add it to an export line", name)
		}
	}
}
