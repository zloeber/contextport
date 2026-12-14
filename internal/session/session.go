package session

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

const CookieName = "contextport_session"

type Data struct {
	Exp  int64  `json:"exp"`
	CSRF string `json:"csrf"`
	Auth bool   `json:"auth"`
}

type Manager struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

func New(key []byte) *Manager {
	copied := append([]byte(nil), key...)
	return &Manager{key: copied, ttl: 12 * time.Hour, now: time.Now}
}

func KeyFromOperatorToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func RandomKey() ([]byte, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (m *Manager) Issue(auth bool) (Data, string, error) {
	csrf, err := randomHex(16)
	if err != nil {
		return Data{}, "", err
	}
	data := Data{Exp: m.now().Add(m.ttl).Unix(), CSRF: csrf, Auth: auth}
	raw, err := m.seal(data)
	if err != nil {
		return Data{}, "", err
	}
	return data, raw, nil
}

func (m *Manager) Parse(value string) (Data, bool) {
	payload, sig, ok := strings.Cut(value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(m.sign(payload))) {
		return Data{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return Data{}, false
	}
	var data Data
	if err := json.Unmarshal(raw, &data); err != nil {
		return Data{}, false
	}
	if data.CSRF == "" || m.now().Unix() > data.Exp {
		return Data{}, false
	}
	return data, true
}

func (m *Manager) seal(data Data) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + m.sign(payload), nil
}

func (m *Manager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.key)
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
