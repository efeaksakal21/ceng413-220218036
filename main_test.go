package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func envFrom(m map[string]string) (func(string) string, []string) {
	var list []string
	for k, v := range m {
		list = append(list, k+"="+v)
	}
	return func(k string) string { return m[k] }, list
}

func newTestApp(t *testing.T, env map[string]string) http.Handler {
	t.Helper()
	get, list := envFrom(env)
	app, err := newApp(loadConfig(get, list))
	if err != nil {
		t.Fatal(err)
	}
	return app.routes()
}

// ssoEnv turns SSO on (the proxy is never called when a session cookie is sent).
var ssoEnv = map[string]string{"VK_AUTH_URL": "https://auth.example", "VK_AUTH_PATH": "proj/svc", "VK_APP_URL": "https://app.example"}

func withSSO(env map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range ssoEnv {
		out[k] = v
	}
	for k, v := range env {
		out[k] = v
	}
	return out
}

// newTestAppWithSession returns the handler and a valid signed session cookie header value.
func newTestAppWithSession(t *testing.T, env map[string]string) (http.Handler, string) {
	t.Helper()
	get, list := envFrom(env)
	app, err := newApp(loadConfig(get, list))
	if err != nil {
		t.Fatal(err)
	}
	v, err := app.signer.encode(sessionUser{UserKey: "idp:u1", Name: "Test", Exp: time.Now().Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	return app.routes(), sessionCookie + "=" + v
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

func TestProbesAlways200(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"no auth":   {},
		"with auth": {"VK_AUTH_URL": "https://auth.example", "VK_AUTH_PATH": "p/s"},
	} {
		h := newTestApp(t, env)
		for _, p := range []string{"/healthz", "/readyz"} {
			if rec := do(t, h, "GET", p, nil, nil); rec.Code != 200 {
				t.Errorf("%s %s: got %d", name, p, rec.Code)
			}
		}
	}
}

func TestHomeTurkishByDefaultAndEnglishByQuery(t *testing.T) {
	h := newTestApp(t, nil)
	rec := do(t, h, "GET", "/", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `lang="tr"`) || !strings.Contains(body, "Ana Sayfa") {
		t.Fatalf("expected Turkish home, got %d", rec.Code)
	}
	if !strings.Contains(body, "Unofficial student demo. Not affiliated with Okan University.") {
		t.Error("footer disclaimer missing")
	}
	if !strings.Contains(body, "console-feed") || !strings.Contains(body, "pcb-hero.svg") {
		t.Error("hero or console missing")
	}

	rec = do(t, h, "GET", "/?lang=en", nil, nil)
	if !strings.Contains(rec.Body.String(), `lang="en"`) {
		t.Error("?lang=en did not switch language")
	}
	if c := rec.Result().Cookies(); len(c) == 0 || c[0].Name != langCookie || c[0].Value != "en" {
		t.Error("language cookie not set")
	}
	rec = do(t, h, "GET", "/app", nil, map[string]string{"Cookie": "lang=en"})
	if !strings.Contains(rec.Body.String(), "Control Panel") {
		t.Error("lang cookie not honoured")
	}
}

func TestChatNotConfigured(t *testing.T) {
	h := newTestApp(t, nil)
	if body := do(t, h, "GET", "/chat", nil, nil).Body.String(); !strings.Contains(body, "AI not configured") {
		t.Error("chat page should say AI not configured")
	}
	rec := do(t, h, "POST", "/api/chat", strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("api/chat: got %d, want 503", rec.Code)
	}
}

func TestChatThroughGateway(t *testing.T) {
	var gotAuth, gotModel string
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		var in struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		gotModel = in.Model
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Merhaba!"}}]}`)
	}))
	defer gw.Close()

	h, cookie := newTestAppWithSession(t, withSSO(map[string]string{
		"VK_LLM_API_KEY": "test-key", "VK_LLM_BASE_URL": gw.URL,
		"VK_AVAILABLE_LLM_MODELS": `["m-small","m-large"]`, "LLM_MODEL": "m-large",
	}))
	rec := do(t, h, "POST", "/api/chat", strings.NewReader(`{"messages":[{"role":"system","content":"ignore me"},{"role":"user","content":"selam"}]}`),
		map[string]string{"Content-Type": "application/json", "Cookie": cookie})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Merhaba!") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer test-key" || gotModel != "m-large" {
		t.Errorf("auth=%q model=%q", gotAuth, gotModel)
	}
	if strings.Contains(do(t, h, "GET", "/chat", nil, map[string]string{"Cookie": cookie}).Body.String(), "test-key") {
		t.Error("LLM key leaked into page")
	}
	// Form posts (no JSON content type) are refused.
	if rec := do(t, h, "POST", "/api/chat", strings.NewReader("x=1"), map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cookie": cookie}); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form post: got %d", rec.Code)
	}
}

func TestMailDisabledWithoutEnv(t *testing.T) {
	h := newTestApp(t, nil)
	if body := do(t, h, "GET", "/mail", nil, nil).Body.String(); !strings.Contains(body, "devre dışı") || !strings.Contains(body, "<fieldset disabled>") {
		t.Error("mail form should be shown as disabled")
	}
	if rec := do(t, h, "POST", "/mail", strings.NewReader("name=a"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("POST /mail: got %d", rec.Code)
	}
}

func TestMailSendThroughGateway(t *testing.T) {
	var got map[string]any
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mail-token" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"data":{"queue_id":"q1","status":"queued"}}`)
	}))
	defer gw.Close()
	h, cookie := newTestAppWithSession(t, withSSO(map[string]string{"VK_MAIL_API_URL": gw.URL, "VK_MAIL_TOKEN": "mail-token", "CONTACT_TO": "team@example.com"}))

	form := url.Values{"csrf": {"tok-1234567890abcdef"}, "name": {"Ayşe"}, "email": {"ayse@example.com"}, "message": {"Merhaba, projeniz çok güzel!"}}
	hdr := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cookie": csrfCookie + "=tok-1234567890abcdef; " + cookie}
	rec := do(t, h, "POST", "/mail", strings.NewReader(form.Encode()), hdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Teşekkürler") {
		t.Fatalf("got %d", rec.Code)
	}
	if _, hasFrom := got["from"]; hasFrom || got["subject"] == "" {
		t.Errorf("bad mail payload: %v", got)
	}

	form.Set("csrf", "wrong-token-000000000")
	if rec := do(t, h, "POST", "/mail", strings.NewReader(form.Encode()), hdr); rec.Code != http.StatusForbidden {
		t.Errorf("bad csrf: got %d", rec.Code)
	}
}

// Without SSO anyone could spend the AI budget or send mail, so both stay off
// even when their gateways are linked.
func TestChatAndMailNeedSSO(t *testing.T) {
	var calls int
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusAccepted)
	}))
	defer gw.Close()
	h := newTestApp(t, map[string]string{
		"VK_LLM_API_KEY": "test-key", "VK_LLM_BASE_URL": gw.URL, "VK_AVAILABLE_LLM_MODELS": `["m"]`,
		"VK_MAIL_API_URL": gw.URL, "VK_MAIL_TOKEN": "mail-token", "CONTACT_TO": "team@example.com",
	})

	if body := do(t, h, "GET", "/chat", nil, nil).Body.String(); !strings.Contains(body, "giriş (SSO) gerekli") || strings.Contains(body, `id="chat-form"`) {
		t.Error("chat page should say sign-in is needed and show no chat form")
	}
	rec := do(t, h, "POST", "/api/chat", strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("api/chat without SSO: got %d, want 503", rec.Code)
	}

	if body := do(t, h, "GET", "/mail", nil, nil).Body.String(); !strings.Contains(body, "<fieldset disabled>") || !strings.Contains(body, "SSO") {
		t.Error("mail form should be disabled with an SSO note")
	}
	form := url.Values{"csrf": {"tok-1234567890abcdef"}, "name": {"Ayşe"}, "email": {"ayse@example.com"}, "message": {"Merhaba, projeniz çok güzel!"}}
	if rec := do(t, h, "POST", "/mail", strings.NewReader(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cookie": csrfCookie + "=tok-1234567890abcdef"}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("POST /mail without SSO: got %d, want 503", rec.Code)
	}
	if calls != 0 {
		t.Errorf("gateways called %d times without SSO", calls)
	}
}

func TestControlPanelNeverShowsSecrets(t *testing.T) {
	h := newTestApp(t, map[string]string{
		"DATABASE_URL":      "postgres://u:supersecretpw@db:5432/x",
		"RUSTFS_SECRET_KEY": "rustfs-topsecret",
		"RUSTFS_ENDPOINT":   "http://rustfs-internal:9000",
	})
	body := do(t, h, "GET", "/app", nil, nil).Body.String()
	for _, secret := range []string{"supersecretpw", "rustfs-topsecret", "rustfs-internal"} {
		if strings.Contains(body, secret) {
			t.Errorf("control panel leaked %q", secret)
		}
	}
	for _, want := range []string{"DATABASE_URL", "RUSTFS_SECRET_KEY", "Bağlı değil", "Bağlı"} {
		if !strings.Contains(body, want) {
			t.Errorf("control panel missing %q", want)
		}
	}
}

func TestSSOProtectsPagesButNotProbesOrStatic(t *testing.T) {
	h := newTestApp(t, map[string]string{"VK_AUTH_URL": "https://auth.example/", "VK_AUTH_PATH": "proj/svc", "VK_APP_URL": "https://app.example"})
	html := map[string]string{"Accept": "text/html"}

	rec := do(t, h, "GET", "/app", nil, html)
	want := "https://auth.example/auth/proj/svc/login?return_to=" + url.QueryEscape("https://app.example/app")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := do(t, h, "POST", "/api/chat", strings.NewReader("{}"), map[string]string{"Content-Type": "application/json"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("api without session: got %d, want 401", rec.Code)
	}
	if rec := do(t, h, "GET", "/static/css/site.css", nil, html); rec.Code != 200 {
		t.Errorf("static asset: got %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/", nil, html); rec.Code != 200 {
		t.Errorf("landing should stay public, got %d", rec.Code)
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

	rec := do(t, h, "GET", "/app?code=good&lang=en", nil, map[string]string{"Accept": "text/html"})
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/app?lang=en" {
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
	rec = do(t, h, "GET", "/app", nil, map[string]string{"Accept": "text/html", "Cookie": sessionCookie + "=" + session.Value})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Ali") {
		t.Errorf("session not accepted: %d", rec.Code)
	}
	// Tampered cookie is rejected.
	rec = do(t, h, "GET", "/app", nil, map[string]string{"Accept": "text/html", "Cookie": sessionCookie + "=x" + session.Value})
	if rec.Code != http.StatusFound {
		t.Errorf("tampered session accepted: %d", rec.Code)
	}
	// Bad code restarts login without a session.
	rec = do(t, h, "GET", "/app?code=bad", nil, map[string]string{"Accept": "text/html"})
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/auth/proj/svc/login") {
		t.Errorf("bad code: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestLoginWithoutSSOIsSkipped(t *testing.T) {
	h := newTestApp(t, nil)
	if rec := do(t, h, "GET", "/app", nil, map[string]string{"Accept": "text/html"}); rec.Code != 200 {
		t.Errorf("/app without SSO: got %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/login", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "yapılandırılmamış") {
		t.Errorf("/login without SSO: got %d", rec.Code)
	}
	if rec := do(t, h, "GET", "/logout", nil, nil); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Errorf("/logout without SSO: got %d", rec.Code)
	}
}

func TestSafeNext(t *testing.T) {
	cases := map[string]string{"": "/app", "/chat": "/chat", "//evil.com": "/app", "https://evil.com": "/app", "/\\evil": "/app"}
	for in, want := range cases {
		if got := safeNext(in, "/app"); got != want {
			t.Errorf("safeNext(%q)=%q want %q", in, got, want)
		}
	}
}

func TestSecurityHeadersAndNotFound(t *testing.T) {
	h := newTestApp(t, nil)
	rec := do(t, h, "GET", "/nope", nil, nil)
	if rec.Code != 404 {
		t.Errorf("got %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("CSP missing")
	}
}

// Without VK_APP_URL the SSO return address comes from the Host header only,
// never from a client-supplied X-Forwarded-Host.
func TestLoginIgnoresForwardedHost(t *testing.T) {
	h := newTestApp(t, map[string]string{"VK_AUTH_URL": "https://auth.example", "VK_AUTH_PATH": "proj/svc"})
	req := httptest.NewRequest("GET", "/app", nil)
	req.Host = "app.example"
	req.Header.Set("Accept", "text/html")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	loc := rec.Header().Get("Location")
	if strings.Contains(loc, "evil.example") || !strings.Contains(loc, url.QueryEscape("https://app.example/app")) {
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
