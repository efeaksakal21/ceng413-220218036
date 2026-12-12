package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const (
	sessionCookie = "vh_session"
	sessionTTL    = 8 * time.Hour
)

// sessionUser is the app-local session, keyed on the platform's user_key.
// It lives in an HMAC-signed cookie so the app stays stateless across replicas.
type sessionUser struct {
	UserKey string `json:"k"`
	IdpID   string `json:"i,omitempty"`
	Email   string `json:"e,omitempty"`
	Name    string `json:"n,omitempty"`
	Exp     int64  `json:"x"`
}

func (u *sessionUser) Display() string {
	if u == nil {
		return ""
	}
	return firstNonEmpty(u.Name, u.Email, "—")
}

type signer struct{ key []byte }

func (s signer) sign(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s signer) encode(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(b)
	return p + "." + s.sign(p), nil
}

func (s signer) decode(token string, v any) bool {
	p, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(p))) {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return false
	}
	return json.Unmarshal(b, v) == nil
}

func (a *App) setSession(w http.ResponseWriter, r *http.Request, u sessionUser) error {
	u.Exp = time.Now().Add(sessionTTL).Unix()
	v, err := a.signer.encode(u)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    v,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (a *App) currentUser(r *http.Request) *sessionUser {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	var u sessionUser
	if !a.signer.decode(c.Value, &u) || u.UserKey == "" || time.Now().Unix() > u.Exp {
		return nil
	}
	return &u
}

func clearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
