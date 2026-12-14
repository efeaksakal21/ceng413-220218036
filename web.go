package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/efeaksakal21/ceng413-220218036/internal/store"
)

// pageData is what every template receives. Data holds the page's own fields.
type pageData struct {
	Title   string
	Active  string // project tab: overview, requirements, tests, sprints
	Project *store.Project
	Msg     string // a short notice after a redirect
	MsgKind string // ok or error
	CSRF    string

	User        *sessionUser
	AuthEnabled bool

	Data any
}

// pageNames are the templates in web/templates, each rendered inside layout.html.
var pageNames = []string{
	"projects.html", "project.html", "epic.html",
	"requirements.html", "requirement.html",
	"tests.html", "testcase.html", "run.html",
	"sprints.html", "sprint.html",
	"notice.html", "login.html",
}

var templateFuncs = template.FuncMap{
	"has":   func(ids []int64, id int64) bool { return slices.Contains(ids, id) },
	"label": label,
	"date":  func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") },
	"lines": func(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") },
	"add":   func(a, b int) int { return a + b },
}

// label turns a stored value (not_run, verified, high...) into display text.
func label(v any) string {
	s := fmt.Sprint(v)
	switch s {
	case "not_run":
		return "Not run"
	case "waiting":
		return "Waiting for tests"
	case "":
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func parseTemplates(webFS fs.FS) (map[string]*template.Template, error) {
	out := make(map[string]*template.Template, len(pageNames))
	for _, p := range pageNames {
		t, err := template.New(p).Funcs(templateFuncs).ParseFS(webFS, "templates/layout.html", "templates/partials.html", "templates/"+p)
		if err != nil {
			return nil, err
		}
		out[p] = t
	}
	return out, nil
}

var flashMessages = map[string]string{
	"saved":    "Saved.",
	"created":  "Created.",
	"deleted":  "Deleted.",
	"copied":   "Copied. You are now editing the copy.",
	"invalid":  "Some fields are empty or too long. Check the form and try again.",
	"archived": "This project is archived. Unarchive it to make changes.",
	"started":  "Test run started. Set a result for each step.",
}

func (a *App) render(w http.ResponseWriter, r *http.Request, status int, page string, d pageData) {
	d.CSRF = csrfFrom(r)
	d.User = a.currentUser(r)
	d.AuthEnabled = a.cfg.AuthEnabled()
	if m, ok := flashMessages[r.URL.Query().Get("msg")]; ok && d.Msg == "" {
		d.Msg = m
		d.MsgKind = "ok"
		if k := r.URL.Query().Get("msg"); k == "invalid" || k == "archived" {
			d.MsgKind = "error"
		}
	}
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

type noticeData struct{ Heading, Text string }

func (a *App) notice(w http.ResponseWriter, r *http.Request, status int, heading, text string) {
	a.render(w, r, status, "notice.html", pageData{Title: heading, Data: noticeData{heading, text}})
}

func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	a.notice(w, r, http.StatusNotFound, "Not found", "This page does not exist, or the item was removed.")
}

// fail answers a store error: not found → 404, invalid → back to the form, else 500.
func (a *App) fail(w http.ResponseWriter, r *http.Request, err error, back string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		a.notFound(w, r)
	case errors.Is(err, store.ErrInvalid):
		redirect(w, r, back, "invalid")
	default:
		slog.Error("request failed", "path", r.URL.Path, "err", err.Error())
		a.notice(w, r, http.StatusInternalServerError, "Something went wrong", "The server could not finish this request. Try again in a moment.")
	}
}

// redirect sends the browser on after a POST (post-redirect-get), with an optional notice.
func redirect(w http.ResponseWriter, r *http.Request, path, msg string) {
	if msg != "" {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		path += sep + "msg=" + url.QueryEscape(msg)
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// requireDB shows a setup notice until the database is linked and migrated.
func (a *App) requireDB(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.db == nil {
			a.notice(w, r, http.StatusServiceUnavailable, "Database not configured",
				"Link a PostgreSQL database to this service so DATABASE_URL is set, then redeploy.")
			return
		}
		if !a.ready.Load() {
			w.Header().Set("Retry-After", "5")
			a.notice(w, r, http.StatusServiceUnavailable, "Starting up", "The database is not ready yet. Reload in a few seconds.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- CSRF: double-submit cookie ---------------------------------------------

const csrfCookie = "vh_csrf"

type csrfKey struct{}

func csrfFrom(r *http.Request) string {
	s, _ := r.Context().Value(csrfKey{}).(string)
	return s
}

// checkCSRF gives every visitor a random token cookie and requires each POST
// form to send the same token back in a hidden field. A form on another site
// cannot read the cookie, so it cannot send a matching field.
func (a *App) checkCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 16 {
			token = c.Value
		} else {
			token = randomToken()
			http.SetCookie(w, &http.Cookie{
				Name: csrfCookie, Value: token, Path: "/", HttpOnly: true,
				Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
			})
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			sent := r.PostFormValue("csrf")
			if c, err := r.Cookie(csrfCookie); err != nil || subtle.ConstantTimeCompare([]byte(sent), []byte(c.Value)) != 1 {
				http.Error(w, "The form expired. Go back, reload the page and try again.", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), csrfKey{}, token)))
	})
}

// ---- form and path helpers --------------------------------------------------

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func formID(r *http.Request, name string) int64 {
	id, _ := strconv.ParseInt(r.PostFormValue(name), 10, 64)
	return id
}

func formIDs(r *http.Request, name string) []int64 {
	var out []int64
	for _, v := range r.PostForm[name] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

// text returns a trimmed form value; ok is false when it is required and empty
// or longer than max characters.
func text(r *http.Request, name string, max int, required bool) (string, bool) {
	v := strings.TrimSpace(strings.ReplaceAll(r.PostFormValue(name), "\r\n", "\n"))
	if (required && v == "") || utf8.RuneCountInString(v) > max {
		return v, false
	}
	return v, true
}

var priorities = []string{"high", "medium", "low"}

func priority(r *http.Request) (string, bool) {
	p := r.PostFormValue("priority")
	return p, slices.Contains(priorities, p)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
