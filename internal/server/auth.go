package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/zloeber/contextport/internal/session"
)

const (
	flashCookie  = "contextport_flash"
	revealCookie = "contextport_reveal"
)

type flashMessage struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

func (h *handler) openOperator() bool {
	return h.cfg.OperatorToken == "" && h.cfg.Loopback()
}

func (h *handler) authorized(data session.Data) bool {
	if h.cfg.OperatorToken != "" {
		return data.Auth
	}
	return h.openOperator()
}

func (h *handler) currentSession(r *http.Request) (session.Data, bool) {
	if h.sessions == nil {
		return session.Data{}, false
	}
	cookie, err := r.Cookie(session.CookieName)
	if err != nil {
		return session.Data{}, false
	}
	return h.sessions.Parse(cookie.Value)
}

func (h *handler) issueSession(w http.ResponseWriter, r *http.Request, auth bool) (session.Data, bool) {
	if h.sessions == nil {
		return session.Data{}, false
	}
	data, raw, err := h.sessions.Issue(auth)
	if err != nil {
		return session.Data{}, false
	}
	http.SetCookie(w, h.sessionCookie(r, raw, int(h.sessionsTTL())))
	return data, true
}

func (h *handler) ensureSession(w http.ResponseWriter, r *http.Request) (session.Data, bool) {
	if data, ok := h.currentSession(r); ok {
		return data, true
	}
	return h.issueSession(w, r, false)
}

func (h *handler) csrfOK(data session.Data, got string) bool {
	sumA := sha256.Sum256([]byte(data.CSRF))
	sumB := sha256.Sum256([]byte(got))
	return subtle.ConstantTimeCompare(sumA[:], sumB[:]) == 1 && data.CSRF != ""
}

func (h *handler) tokenOK(got string) bool {
	sumA := sha256.Sum256([]byte(h.cfg.OperatorToken))
	sumB := sha256.Sum256([]byte(got))
	return subtle.ConstantTimeCompare(sumA[:], sumB[:]) == 1
}

func (h *handler) requireOperator(w http.ResponseWriter, r *http.Request, data session.Data, ok bool) bool {
	if ok && h.authorized(data) {
		return true
	}
	if r.Method == http.MethodGet {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return false
	}
	http.Error(w, "sign in required", http.StatusUnauthorized)
	return false
}

func (h *handler) setFlash(w http.ResponseWriter, r *http.Request, level, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len(text) > 240 {
		text = text[:240]
	}
	raw, err := json.Marshal(flashMessage{Level: level, Text: text})
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     flashCookie,
		Value:    base64.RawURLEncoding.EncodeToString(raw),
		Path:     "/",
		MaxAge:   120,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func (h *handler) consumeFlash(w http.ResponseWriter, r *http.Request) flashMessage {
	cookie, err := r.Cookie(flashCookie)
	if err != nil {
		return flashMessage{}
	}
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return flashMessage{}
	}
	var msg flashMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return flashMessage{}
	}
	return msg
}

func (h *handler) setReveal(w http.ResponseWriter, r *http.Request, scope, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     revealCookie,
		Value:    scope + "|" + token,
		Path:     "/",
		MaxAge:   120,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

func (h *handler) consumeReveal(w http.ResponseWriter, r *http.Request) (scope, token string) {
	cookie, err := r.Cookie(revealCookie)
	if err != nil || cookie.Value == "" {
		return "", ""
	}
	http.SetCookie(w, &http.Cookie{Name: revealCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	scope, token, ok := strings.Cut(cookie.Value, "|")
	if !ok || token == "" {
		return "read", cookie.Value
	}
	return scope, token
}

func (h *handler) apiBase(r *http.Request) string {
	if h.tunnel != nil {
		if origin := strings.TrimRight(h.tunnel.Status().Origin, "/"); origin != "" {
			return origin + "/api/v1"
		}
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/api/v1"
}

func (h *handler) publicURL(r *http.Request, token string) string {
	if h.tunnel != nil {
		if origin := h.tunnel.Status().Origin; origin != "" {
			return origin + "/s/" + token + "/"
		}
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/s/" + token + "/"
}

func (h *handler) sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     session.CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	}
}

func (h *handler) sessionsTTL() int {
	return 12 * 60 * 60
}

func (h *handler) redirect(w http.ResponseWriter, r *http.Request, level, text string) {
	h.setFlash(w, r, level, text)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
