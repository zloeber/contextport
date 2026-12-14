package tunnel

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
)

func TestReadCloudflareURL(t *testing.T) {
	got, err := ReadCloudflareURL(strings.NewReader("starting\nhttps://abc-def.trycloudflare.com ready\n"), time.Second)
	if err != nil || got != "https://abc-def.trycloudflare.com" {
		t.Fatalf("url = %q err = %v", got, err)
	}
}

func TestReadCloudflareURLTimeout(t *testing.T) {
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	_, err := ReadCloudflareURL(reader, 30*time.Millisecond)
	if err == nil || err.Error() != ErrTimedOut {
		t.Fatalf("err = %v", err)
	}
}

func TestReadCloudflareURLStopped(t *testing.T) {
	_, err := ReadCloudflareURL(strings.NewReader("no address\n"), time.Second)
	if err == nil || err.Error() != ErrStopped {
		t.Fatalf("err = %v", err)
	}
}

func TestNamedOrigin(t *testing.T) {
	if got := NamedOrigin("tunnel.example.com"); got != "https://tunnel.example.com" {
		t.Fatalf("origin = %s", got)
	}
}

func TestOpenMissingBinaryOmitsToken(t *testing.T) {
	orig := LookPath
	LookPath = func(string) (string, error) { return "", errors.New("missing") }
	t.Cleanup(func() { LookPath = orig })

	_, err := Open(context.Background(), config.TunnelConfig{
		Mode:  config.TunnelQuick,
		Token: "super-secret-token",
	}, "http://127.0.0.1:8081")
	if err == nil || err.Error() != ErrNotInstalled {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("token leaked in %v", err)
	}
}
