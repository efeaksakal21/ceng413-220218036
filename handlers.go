package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"time"
)

// pageData is what every template receives.
type pageData struct {
	Lang   string
	Path   string
	Title  string // i18n key
	Active string

	User        *sessionUser
	AuthEnabled bool

	ChatEnabled  bool
	ChatModel    string
	MailEnabled  bool
	ChatNeedsSSO bool // AI gateway is set up but SSO is off
	MailNeedsSSO bool // mail gateway is set up but SSO is off

	Components   []component
	ConsoleLines string // JSON, read by console.js from a data attribute

	Form      mailForm
	CSRF      string
	Flash     string // i18n key
	FlashKind string

	Year int
}

func (p pageData) T(key string) string { return translate(p.Lang, key) }

// OtherLang is the target of the language switch.
func (p pageData) OtherLang() string {
	if p.Lang == "en" {
		return "tr"
	}
	return "en"
}

type component struct {
	Key    string // i18n key for the name
	Linked bool
	Vars   []string // variable names only, never values
}

func (a *App) components() []component {
	presence := func(names ...string) []string {
		var out []string
		for _, n := range names {
			if a.cfg.hasEnv(n) {
				out = append(out, n)
			}
		}
		return out
	}
	rustfs := a.cfg.envWithPrefix("RUSTFS_")
	return []component{
		{Key: "comp.postgres", Linked: a.cfg.hasEnv("DATABASE_URL"), Vars: presence("DATABASE_URL")},
		{Key: "comp.redis", Linked: a.cfg.hasEnv("REDIS_URL"), Vars: presence("REDIS_URL")},
		{Key: "comp.rustfs", Linked: len(rustfs) > 0, Vars: rustfs},
		{Key: "comp.ai", Linked: a.cfg.LLMEnabled(), Vars: presence("VK_LLM_API_KEY", "VK_LLM_BASE_URL", "VK_AVAILABLE_LLM_MODELS")},
		{Key: "comp.mail", Linked: a.cfg.MailGatewayLinked(), Vars: presence("VK_MAIL_API_URL", "VK_MAIL_USER", "VK_MAIL_TOKEN", "CONTACT_TO")},
		{Key: "comp.sso", Linked: a.cfg.AuthEnabled(), Vars: presence("VK_AUTH_URL", "VK_AUTH_PATH", "VK_APP_URL")},
	}
}

func parseTemplates(webFS fs.FS) (map[string]*template.Template, error) {
	pages := []string{"home.html", "chat.html", "mail.html", "app.html", "login.html", "notfound.html"}
	out := make(map[string]*template.Template, len(pages))
	for _, p := range pages {
		t, err := template.New(p).ParseFS(webFS, "templates/layout.html", "templates/partials.html", "templates/"+p)
		if err != nil {
			return nil, err
		}
		out[p] = t
	}
	return out, nil
}

func (a *App) render(w http.ResponseWriter, r *http.Request, status int, page string, d pageData) {
	d.Lang = detectLang(w, r)
	d.Path = r.URL.Path
	d.User = a.currentUser(r)
	d.AuthEnabled = a.cfg.AuthEnabled()
	d.ChatEnabled = a.cfg.ChatAvailable()
	d.ChatModel = a.cfg.ChatModel()
	d.MailEnabled = a.cfg.MailAvailable()
	d.ChatNeedsSSO = a.cfg.LLMEnabled() && !a.cfg.AuthEnabled()
	d.MailNeedsSSO = a.cfg.MailEnabled() && !a.cfg.AuthEnabled()
	d.Year = time.Now().Year()

	var buf bytes.Buffer
	if err := a.tmpl[page].ExecuteTemplate(&buf, "layout", d); err != nil {
		slog.Error("template render failed", "page", page, "err", err.Error())
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (a *App) handleHome(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(w, r)
	lines, _ := json.Marshal(consoleLines[lang])
	a.render(w, r, http.StatusOK, "home.html", pageData{Title: "home.title", Active: "home", ConsoleLines: string(lines)})
}

func (a *App) handleChatPage(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusOK, "chat.html", pageData{Title: "chat.title", Active: "chat"})
}

func (a *App) handleApp(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusOK, "app.html", pageData{Title: "app.title", Active: "app", Components: a.components()})
}

func (a *App) handleNotFound(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, http.StatusNotFound, "notfound.html", pageData{Title: "notfound.title"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
