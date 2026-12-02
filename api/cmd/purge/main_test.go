package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestRunRefusesBadArguments(t *testing.T) {
	env := func(string) string { return "" }
	tenant, person := "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e0f", "0192f0c4-7d2a-7b1e-9c3f-5a6b7c8d9e10"
	tests := []struct {
		args []string
		want string
	}{
		{nil, "usage"},
		{[]string{"delete"}, "usage"},
		{[]string{"retention", "now"}, "usage"},
		{[]string{"erase", "-tenant", tenant, "-person", person, "-reason", "Ticket 1", "extra"}, "usage"},
		{[]string{"erase", "-tenant", "x", "-person", person, "-reason", "Ticket 1"}, "-tenant"},
		{[]string{"erase", "-tenant", tenant, "-person", "", "-reason", "Ticket 1"}, "-person"},
		{[]string{"erase", "-tenant", tenant, "-person", person, "-reason", "Ticket 1"}, "DATABASE_URL"},
		{[]string{"retention"}, "DATABASE_URL"},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		err := run(t.Context(), tt.args, env, &out, time.Now)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("run(%q) = %v, want an error about %s", tt.args, err, tt.want)
		}
		if out.Len() != 0 {
			t.Errorf("run(%q) printed %q", tt.args, out.String())
		}
	}
}
