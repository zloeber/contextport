package capability

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestNewTokenShape(t *testing.T) {
	raw, hash, prefix, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 32 {
		t.Fatalf("raw decodes to %d bytes", len(decoded))
	}
	if strings.ContainsAny(raw, "+/=") {
		t.Fatalf("raw = %q", raw)
	}
	if prefix != raw[:6] {
		t.Fatalf("prefix = %q", prefix)
	}
	sum := sha256.Sum256([]byte(raw))
	if hash != hex.EncodeToString(sum[:]) || hash != HashToken(raw) {
		t.Fatalf("hash = %q", hash)
	}
}
