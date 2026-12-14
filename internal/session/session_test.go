package session

import (
	"testing"
	"time"
)

func TestRoundTripAndTamper(t *testing.T) {
	mgr := New([]byte("test-key"))
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	mgr.now = func() time.Time { return now }

	data, raw, err := mgr.Issue(true)
	if err != nil {
		t.Fatal(err)
	}
	parsed, ok := mgr.Parse(raw)
	if !ok || !parsed.Auth || parsed.CSRF != data.CSRF {
		t.Fatalf("parsed = %#v ok=%v", parsed, ok)
	}
	if _, ok := mgr.Parse(raw + "x"); ok {
		t.Fatal("expected tampered cookie to fail")
	}

	mgr.now = func() time.Time { return now.Add(13 * time.Hour) }
	if _, ok := mgr.Parse(raw); ok {
		t.Fatal("expected expired cookie to fail")
	}
}
