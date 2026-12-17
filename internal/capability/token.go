package capability

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// NewToken returns a raw capability, its SHA-256 hex hash, and a 6-character prefix.
// The raw value is 32 crypto/rand bytes encoded with base64.RawURLEncoding.
func NewToken() (raw, hash, prefix string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashToken(raw), raw[:6], nil
}

// HashToken is the SHA-256 hex digest of a raw capability token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
