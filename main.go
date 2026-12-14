// Command server is an unofficial student showcase for Okan University
// Computer Engineering. Unofficial student demo. Not affiliated with Okan University.
package main

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
)

//go:embed web
var embedded embed.FS

const shutdownGrace = 20 * time.Second

type App struct {
	cfg    Config
	tmpl   map[string]*template.Template
	signer signer
	client *http.Client
	static fs.FS
}

func newApp(cfg Config) (*App, error) {
	webFS, err := fs.Sub(embedded, "web")
	if err != nil {
		return nil, err
	}
	tmpl, err := parseTemplates(webFS)
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(webFS, "static")
	if err != nil {
		return nil, err
	}
	return &App{
		cfg:    cfg,
		tmpl:   tmpl,
		signer: signer{key: cfg.SessionSecret},
		client: &http.Client{Timeout: 90 * time.Second},
		static: static,
	}, nil
}

func (a *App) routes() http.Handler {
	root := http.NewServeMux()

	// 1. Probes first: never behind auth.
	root.HandleFunc("GET /healthz", okText)
	root.HandleFunc("GET /readyz", okText)

	// 2. Static assets: never redirected to login.
	files := http.StripPrefix("/static/", http.FileServerFS(a.static))
	root.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		files.ServeHTTP(w, r)
	}))

	// 3. Pages: the ?code= SSO callback is exchanged before any auth gate.
	pages := http.NewServeMux()
	pages.HandleFunc("GET /{$}", a.handleHome)
	pages.HandleFunc("GET /login", a.handleLogin)
	pages.HandleFunc("GET /logout", a.handleLogout)
	pages.HandleFunc("POST /logout", a.handleLogout)
	pages.HandleFunc("GET /chat", a.requireUser(a.handleChatPage))
	pages.HandleFunc("POST /api/chat", a.requireUser(a.handleChatAPI))
	pages.HandleFunc("GET /mail", a.requireUser(a.handleMailPage))
	pages.HandleFunc("POST /mail", a.requireUser(a.handleMailSubmit))
	pages.HandleFunc("GET /app", a.requireUser(a.handleApp))
	pages.HandleFunc("/", a.handleNotFound)
	root.Handle("/", a.withCodeExchange(pages))

	return securityHeaders(accessLog(root))
}

func okText(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok\n"))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// accessLog logs method, path and status. Never the query string (it can carry SSO codes).
func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
	})
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err.Error())
		os.Exit(1)
	}
}

func run() error {
	if limit, ok := memoryLimitFromCgroup(os.Getenv, cgroupMemoryFiles); ok {
		debug.SetMemoryLimit(limit)
		slog.Info("go memory limit set from container limit", "bytes", limit)
	}

	cfg := loadConfig(os.Getenv, os.Environ())
	app, err := newApp(cfg)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "port", cfg.Port, "sso", cfg.AuthEnabled(), "ai", cfg.LLMEnabled(), "mail", cfg.MailEnabled())
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	slog.Info("shutdown signal received; draining", "grace", shutdownGrace.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	slog.Info("shutdown complete")
	return nil
}
