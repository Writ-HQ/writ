package ratelimit

import (
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func TestRedisLimits(t *testing.T) {
	server := miniredis.RunT(t)
	r, err := NewRedis("redis://" + server.Addr() + "/0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	limit := PerMinute(3)
	for i := range 3 {
		d, err := r.Allow(t.Context(), "address", "192.0.2.1", limit)
		if err != nil || !d.Allowed {
			t.Fatalf("request %d = %+v, %v; want allowed", i+1, d, err)
		}
	}
	d, err := r.Allow(t.Context(), "address", "192.0.2.1", limit)
	if err != nil || d.Allowed || d.RetryAfter <= 0 || d.RetryAfter > time.Minute {
		t.Errorf("request 4 = %+v, %v; want refused with a wait", d, err)
	}
	// Another caller, or the same one in another scope, has its own count.
	if d, err := r.Allow(t.Context(), "address", "192.0.2.2", limit); err != nil || !d.Allowed {
		t.Errorf("another address = %+v, %v", d, err)
	}
	if d, err := r.Allow(t.Context(), "user", "192.0.2.1", limit); err != nil || !d.Allowed {
		t.Errorf("another scope = %+v, %v", d, err)
	}
	// Nothing in Redis holds the address in the clear.
	for _, k := range server.Keys() {
		if strings.Contains(k, "192.0.2") {
			t.Errorf("key %q holds the address", k)
		}
	}
}

func TestRedisDown(t *testing.T) {
	server := miniredis.RunT(t)
	r, err := NewRedis("redis://:not-a-real-secret@" + server.Addr() + "/0")
	if err != nil {
		t.Fatal(err)
	}
	server.Close()
	if _, err := r.Allow(t.Context(), "address", "192.0.2.1", PerMinute(1)); err == nil {
		t.Error("Allow with Redis down = nil error")
	}
	if _, err := NewRedis("not a url :not-a-real-secret"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("NewRedis(bad) = %v", err)
	}
}

func TestKey(t *testing.T) {
	if Key("address", "a") == Key("user", "a") || Key("address", "a") == Key("address", "b") {
		t.Error("keys collide")
	}
	if !strings.HasPrefix(Key("user", "a"), "writ:rl:user:") {
		t.Errorf("Key = %q", Key("user", "a"))
	}
}
