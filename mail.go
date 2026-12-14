package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

const csrfCookie = "vh_csrf"

type mailForm struct {
	Name    string
	Email   string
	Message string
}

func (f mailForm) valid() bool {
	n := utf8.RuneCountInString(f.Name)
	m := utf8.RuneCountInString(f.Message)
	if n < 1 || n > 100 || m < 10 || m > 4000 || len(f.Email) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(f.Email)
	return err == nil && addr.Address == f.Email
}

// csrfToken returns the double-submit token, setting the cookie when missing.
func csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 16 {
		return c.Value
	}
	t := randomToken()
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookie, Value: t, Path: "/mail", HttpOnly: true,
		Secure: isHTTPS(r), SameSite: http.SameSiteStrictMode,
	})
	return t
}

func (a *App) handleMailPage(w http.ResponseWriter, r *http.Request) {
	d := pageData{Title: "mail.title", Active: "mail"}
	if a.cfg.MailAvailable() {
		d.CSRF = csrfToken(w, r)
	}
	a.render(w, r, http.StatusOK, "mail.html", d)
}

func (a *App) handleMailSubmit(w http.ResponseWriter, r *http.Request) {
	d := pageData{Title: "mail.title", Active: "mail"}
	if !a.cfg.MailAvailable() {
		a.render(w, r, http.StatusServiceUnavailable, "mail.html", d)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		d.Flash, d.FlashKind = "mail.invalid", "error"
		a.render(w, r, http.StatusBadRequest, "mail.html", d)
		return
	}
	d.CSRF = csrfToken(w, r)
	d.Form = mailForm{
		Name:    strings.TrimSpace(r.PostFormValue("name")),
		Email:   strings.TrimSpace(r.PostFormValue("email")),
		Message: strings.TrimSpace(r.PostFormValue("message")),
	}

	if subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(d.CSRF)) != 1 {
		d.Flash, d.FlashKind = "mail.csrf", "error"
		a.render(w, r, http.StatusForbidden, "mail.html", d)
		return
	}
	// Honeypot: bots fill every field. Pretend success, send nothing.
	if r.PostFormValue("website") != "" {
		d.Form = mailForm{}
		d.Flash, d.FlashKind = "mail.ok", "ok"
		a.render(w, r, http.StatusOK, "mail.html", d)
		return
	}
	if !d.Form.valid() {
		d.Flash, d.FlashKind = "mail.invalid", "error"
		a.render(w, r, http.StatusUnprocessableEntity, "mail.html", d)
		return
	}
	if err := a.sendMail(r.Context(), d.Form); err != nil {
		d.Flash, d.FlashKind = "mail.fail", "error"
		a.render(w, r, http.StatusBadGateway, "mail.html", d)
		return
	}
	d.Form = mailForm{}
	d.Flash, d.FlashKind = "mail.ok", "ok"
	a.render(w, r, http.StatusOK, "mail.html", d)
}

type mailError struct{ status int }

func (e mailError) Error() string { return "mail gateway returned " + http.StatusText(e.status) }

// sendMail posts to the VibeHub mail gateway. No "from": the platform sets the sender.
func (a *App) sendMail(ctx context.Context, f mailForm) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace("[CENG Vitrin] " + f.Name)
	text := "Ad / Name: " + f.Name + "\nE-posta / Email: " + f.Email + "\n\n" + f.Message + "\n"
	body, _ := json.Marshal(map[string]any{"to": a.cfg.ContactTo, "subject": subject, "text": text})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.MailURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.MailToken)
	resp, err := a.client.Do(req)
	if err != nil {
		slog.Warn("mail gateway request failed", "err", err.Error())
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		slog.Warn("mail gateway rejected message", "status", resp.StatusCode)
		return mailError{resp.StatusCode}
	}
	return nil
}
