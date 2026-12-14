package main

import (
	"crypto/rand"
	"log/slog"
	"strconv"
	"strings"
)

// Config holds everything the app reads from the environment.
// Secret values live here only in memory; they are never rendered or logged.
type Config struct {
	Port string

	// PostgreSQL connection (platform-injected when the database component is linked).
	DatabaseURL string
	DBPoolMax   int32

	// SSO through the VibeHub auth proxy (platform-injected, optional).
	AuthURL  string
	AuthPath string
	AppURL   string

	// Signing key for the session cookie.
	SessionSecret []byte
}

// defaultPoolMax keeps each replica small: several replicas share one database.
const defaultPoolMax = 5

func loadConfig(getenv func(string) string) Config {
	c := Config{
		Port:        firstNonEmpty(getenv("PORT"), "8080"),
		DatabaseURL: getenv("DATABASE_URL"),
		DBPoolMax:   defaultPoolMax,
		AuthURL:     strings.TrimRight(getenv("VK_AUTH_URL"), "/"),
		AuthPath:    getenv("VK_AUTH_PATH"),
		AppURL:      strings.TrimRight(getenv("VK_APP_URL"), "/"),
	}
	if raw := getenv("DB_POOL_MAX"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			c.DBPoolMax = int32(n)
		} else {
			slog.Warn("DB_POOL_MAX must be a number from 1 to 100; using the default", "default", defaultPoolMax)
		}
	}

	if s := getenv("SESSION_SECRET"); len(s) >= 32 {
		c.SessionSecret = []byte(s)
	} else {
		c.SessionSecret = make([]byte, 32)
		_, _ = rand.Read(c.SessionSecret)
		if c.AuthEnabled() {
			slog.Warn("SESSION_SECRET missing or shorter than 32 chars; using a per-process key (sessions will not survive restarts or span replicas)")
		}
	}
	return c
}

func (c Config) AuthEnabled() bool { return c.AuthURL != "" && c.AuthPath != "" }

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
