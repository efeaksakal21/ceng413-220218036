package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// SSO via the VibeHub auth proxy. Active only when VK_AUTH_URL and VK_AUTH_PATH
// are set; otherwise every page is open so the first deploy works.

// origin is the app's public base URL: VK_APP_URL when injected, else the request host.
// X-Forwarded-Host is ignored: a client can set it freely, and it would end up in the
// SSO return_to address.
func (a *App) origin(r *http.Request) string {
	if a.cfg.AppURL != "" {
		return a.cfg.AppURL
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (a *App) proxyURL(action string) string {
	// VK_AUTH_PATH is used verbatim, per the platform contract.
	return a.cfg.AuthURL + "/auth/" + a.cfg.AuthPath + "/" + action
}

func (a *App) loginURL(r *http.Request, pathAndQuery string) string {
	return a.proxyURL("login") + "?return_to=" + url.QueryEscape(a.origin(r)+pathAndQuery)
}

// safeNext accepts only same-site relative paths.
func safeNext(s, fallback string) string {
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "/\\") {
		return fallback
	}
	return s
}

// withCodeExchange handles the ?code= callback before any auth gate runs.
func (a *App) withCodeExchange(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if !a.cfg.AuthEnabled() || code == "" || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		clean := *r.URL
		q := clean.Query()
		q.Del("code")
		clean.RawQuery = q.Encode()
		cleanURI := clean.RequestURI()

		u, ok := a.exchangeCode(r.Context(), code)
		if !ok {
			http.Redirect(w, r, a.loginURL(r, cleanURI), http.StatusFound)
			return
		}
		if err := a.setSession(w, r, u); err != nil {
			http.Error(w, "session error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, cleanURI, http.StatusFound)
	})
}

func (a *App) exchangeCode(ctx context.Context, code string) (sessionUser, bool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	form := url.Values{"code": {code}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.proxyURL("token"), strings.NewReader(form.Encode()))
	if err != nil {
		return sessionUser{}, false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.client.Do(req)
	if err != nil {
		slog.Warn("sso token exchange failed", "err", err.Error())
		return sessionUser{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.Warn("sso token exchange rejected", "status", resp.StatusCode)
		return sessionUser{}, false
	}
	var body struct {
		UserKey string `json:"user_key"`
		IdpID   string `json:"idp_id"`
		Email   string `json:"email"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body); err != nil || body.UserKey == "" {
		return sessionUser{}, false
	}
	return sessionUser{UserKey: body.UserKey, IdpID: body.IdpID, Email: body.Email, Name: body.Name}, true
}

var staticExt = map[string]bool{
	".js": true, ".css": true, ".map": true, ".png": true, ".jpg": true, ".jpeg": true,
	".gif": true, ".svg": true, ".ico": true, ".webp": true, ".woff": true, ".woff2": true,
	".ttf": true, ".eot": true,
}

// requireUser protects a route when SSO is on. Browser navigations are sent to
// the login page; API calls get a 401 JSON so fetch() does not follow into HTML.
func (a *App) requireUser(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.cfg.AuthEnabled() || staticExt[strings.ToLower(path.Ext(r.URL.Path))] || a.currentUser(r) != nil {
			h(w, r)
			return
		}
		isDocument := strings.Contains(r.Header.Get("Accept"), "text/html") && !strings.HasPrefix(r.URL.Path, "/api/")
		if !isDocument {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
			return
		}
		http.Redirect(w, r, a.loginURL(r, r.URL.RequestURI()), http.StatusFound)
	}
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !a.cfg.AuthEnabled() {
		a.render(w, r, http.StatusOK, "login.html", pageData{Title: "login.title"})
		return
	}
	next := safeNext(r.URL.Query().Get("next"), "/app")
	http.Redirect(w, r, a.loginURL(r, next), http.StatusFound)
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	clearSession(w, r)
	if !a.cfg.AuthEnabled() {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	http.Redirect(w, r, a.proxyURL("logout")+"?return_to="+url.QueryEscape(a.origin(r)+"/"), http.StatusFound)
}
