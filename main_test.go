package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func newTestApp(t *testing.T, env map[string]string) http.Handler {
	t.Helper()
	app, err := newApp(loadConfig(func(k string) string { return env[k] }))
	if err != nil {
		t.Fatal(err)
	}
	return app.routes()
}

func do(t *testing.T, h http.Handler, method, target string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSSOProtectsPagesButNotProbesOrStatic(t *testing.T) {
	h := newTestApp(t, map[string]string{"VK_AUTH_URL": "https://auth.example/", "VK_AUTH_PATH": "proj/svc", "VK_APP_URL": "https://app.example"})
	html := map[string]string{"Accept": "text/html"}

	rec := do(t, h, "GET", "/p/1", nil, html)
	want := "https://auth.example/auth/proj/svc/login?return_to=" + url.QueryEscape("https://app.example/p/1")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := do(t, h, "GET", "/p/1/sprints/1/board", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("board fetch without session: got %d, want 401", rec.Code)
	}
	if rec := do(t, h, "GET", "/static/css/site.css", nil, html); rec.Code != 200 {
		t.Errorf("static asset: got %d", rec.Code)
	}
	for _, p := range []string{"/healthz", "/readyz"} {
		if rec := do(t, h, "GET", p, nil, nil); rec.Code == http.StatusFound || rec.Code == http.StatusUnauthorized {
			t.Errorf("%s behind auth: %d", p, rec.Code)
		}
	}
}

func TestSSOCodeExchangeCreatesSession(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != "/auth/proj/svc/token" || r.PostForm.Get("code") != "good" {
			w.WriteHeader(http.StatusGone)
			return
		}
		_, _ = io.WriteString(w, `{"user_key":"idp1:sub1","idp_id":"idp1","email":"a@example.com","name":"Ali"}`)
	}))
	defer proxy.Close()
	h := newTestApp(t, map[string]string{"VK_AUTH_URL": proxy.URL, "VK_AUTH_PATH": "proj/svc", "VK_APP_URL": "https://app.example"})

	rec := do(t, h, "GET", "/p/1?code=good&x=1", nil, map[string]string{"Accept": "text/html"})
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/p/1?x=1" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			session = c
		}
	}
	if session == nil || !session.HttpOnly {
		t.Fatal("no HttpOnly session cookie")
	}
	// No database in this test, so the page is the setup notice, shown to the signed-in user.
	rec = do(t, h, "GET", "/p/1", nil, map[string]string{"Accept": "text/html", "Cookie": sessionCookie + "=" + session.Value})
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Ali") {
		t.Errorf("session not accepted: %d", rec.Code)
	}
	// Tampered cookie is rejected.
	rec = do(t, h, "GET", "/p/1", nil, map[string]string{"Accept": "text/html", "Cookie": sessionCookie + "=x" + session.Value})
	if rec.Code != http.StatusFound {
		t.Errorf("tampered session accepted: %d", rec.Code)
	}
	// Bad code restarts login without a session.
	rec = do(t, h, "GET", "/p/1?code=bad", nil, map[string]string{"Accept": "text/html"})
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/auth/proj/svc/login") {
		t.Errorf("bad code: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestProbesWithoutDatabase(t *testing.T) {
	h := newTestApp(t, nil)
	if rec := do(t, h, "GET", "/healthz", nil, nil); rec.Code != 200 {
		t.Errorf("healthz: got %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/readyz", nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("readyz without a database: got %d, want 503", rec.Code)
	}
	rec := do(t, h, "GET", "/", nil, nil)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Database not configured") {
		t.Errorf("home without a database: got %d", rec.Code)
	}
}

func TestPostNeedsCSRFToken(t *testing.T) {
	h := newTestApp(t, nil)
	form := "name=X&csrf=aaaaaaaaaaaaaaaaaaaa"
	ct := "application/x-www-form-urlencoded"
	if rec := do(t, h, "POST", "/projects", strings.NewReader(form), map[string]string{"Content-Type": ct}); rec.Code != http.StatusForbidden {
		t.Errorf("no cookie: got %d, want 403", rec.Code)
	}
	if rec := do(t, h, "POST", "/projects", strings.NewReader(form), map[string]string{"Content-Type": ct, "Cookie": csrfCookie + "=bbbbbbbbbbbbbbbbbbbb"}); rec.Code != http.StatusForbidden {
		t.Errorf("wrong token: got %d, want 403", rec.Code)
	}
	// Matching token passes the check (then meets the missing database).
	if rec := do(t, h, "POST", "/projects", strings.NewReader(form), map[string]string{"Content-Type": ct, "Cookie": csrfCookie + "=aaaaaaaaaaaaaaaaaaaa"}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("good token: got %d, want 503", rec.Code)
	}
}

func TestDBPoolMax(t *testing.T) {
	for raw, want := range map[string]int32{"": defaultPoolMax, "12": 12, "0": defaultPoolMax, "abc": defaultPoolMax, "500": defaultPoolMax} {
		c := loadConfig(func(k string) string {
			if k == "DB_POOL_MAX" {
				return raw
			}
			return ""
		})
		if c.DBPoolMax != want {
			t.Errorf("DB_POOL_MAX=%q: got %d want %d", raw, c.DBPoolMax, want)
		}
	}
}

func TestSafeNext(t *testing.T) {
	cases := map[string]string{"": "/", "/p/2": "/p/2", "//evil.com": "/", "https://evil.com": "/", "/\\evil": "/"}
	for in, want := range cases {
		if got := safeNext(in, "/"); got != want {
			t.Errorf("safeNext(%q)=%q want %q", in, got, want)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newTestApp(t, nil)
	rec := do(t, h, "GET", "/", nil, nil)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("security headers missing")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("CSP missing")
	}
}

// Without VK_APP_URL the SSO return address comes from the Host header only,
// never from a client-supplied X-Forwarded-Host.
func TestLoginIgnoresForwardedHost(t *testing.T) {
	h := newTestApp(t, map[string]string{"VK_AUTH_URL": "https://auth.example", "VK_AUTH_PATH": "proj/svc"})
	req := httptest.NewRequest("GET", "/p/1", nil)
	req.Host = "app.example"
	req.Header.Set("Accept", "text/html")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	loc := rec.Header().Get("Location")
	if strings.Contains(loc, "evil.example") || !strings.Contains(loc, url.QueryEscape("https://app.example/p/1")) {
		t.Errorf("return_to built from the wrong host: %q", loc)
	}
}

func TestMemoryLimitFromCgroup(t *testing.T) {
	dir := t.TempDir()
	write := func(name, v string) string {
		p := dir + "/" + name
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	noEnv := func(string) string { return "" }
	limited := write("v2", "367001600\n")
	unlimited := write("v2max", "max\n")
	v1unlimited := write("v1", "9223372036854771712\n")

	if got, ok := memoryLimitFromCgroup(noEnv, []string{limited}); !ok || got != 367001600/10*9 {
		t.Errorf("limited: got %d %v", got, ok)
	}
	if _, ok := memoryLimitFromCgroup(noEnv, []string{dir + "/missing", unlimited}); ok {
		t.Error("v2 max should mean no limit")
	}
	if _, ok := memoryLimitFromCgroup(noEnv, []string{v1unlimited}); ok {
		t.Error("v1 huge value should mean no limit")
	}
	if _, ok := memoryLimitFromCgroup(func(k string) string {
		if k == "GOMEMLIMIT" {
			return "100MiB"
		}
		return ""
	}, []string{limited}); ok {
		t.Error("GOMEMLIMIT set: runtime value must win")
	}
}
