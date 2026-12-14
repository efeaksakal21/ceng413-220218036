package main

import (
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"slices"
	"sort"
	"strings"
)

// Config holds everything the app reads from the environment.
// Secret values live here only in memory; they are never rendered.
type Config struct {
	Port string

	// SSO through the VibeHub auth proxy (platform-injected).
	AuthURL  string
	AuthPath string
	AppURL   string

	// Signing key for the session and CSRF cookies.
	SessionSecret []byte

	// AI gateway (platform-injected).
	LLMKey     string
	LLMBaseURL string
	LLMModels  []string
	LLMPrefer  string // optional LLM_MODEL preference

	// Mail gateway (platform-injected) and contact form recipients.
	MailURL   string
	MailToken string
	ContactTo []string

	// Names (never values) of environment variables, for the control panel.
	envNames []string
}

func loadConfig(getenv func(string) string, environ []string) Config {
	c := Config{
		Port:       firstNonEmpty(getenv("PORT"), "8080"),
		AuthURL:    strings.TrimRight(getenv("VK_AUTH_URL"), "/"),
		AuthPath:   getenv("VK_AUTH_PATH"),
		AppURL:     strings.TrimRight(getenv("VK_APP_URL"), "/"),
		LLMKey:     getenv("VK_LLM_API_KEY"),
		LLMBaseURL: normalizeLLMBase(getenv("VK_LLM_BASE_URL")),
		LLMPrefer:  getenv("LLM_MODEL"),
		MailURL:    getenv("VK_MAIL_API_URL"),
		MailToken:  getenv("VK_MAIL_TOKEN"),
		ContactTo:  splitList(getenv("CONTACT_TO")),
	}

	if raw := getenv("VK_AVAILABLE_LLM_MODELS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &c.LLMModels); err != nil {
			slog.Warn("VK_AVAILABLE_LLM_MODELS is not a JSON array; ignoring")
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

	for _, kv := range environ {
		if name, _, ok := strings.Cut(kv, "="); ok && name != "" {
			c.envNames = append(c.envNames, name)
		}
	}
	sort.Strings(c.envNames)
	return c
}

func (c Config) AuthEnabled() bool { return c.AuthURL != "" && c.AuthPath != "" }

// ChatModel picks LLM_MODEL when it is allowed, else the first allowed model.
func (c Config) ChatModel() string {
	if c.LLMPrefer != "" && slices.Contains(c.LLMModels, c.LLMPrefer) {
		return c.LLMPrefer
	}
	if len(c.LLMModels) > 0 {
		return c.LLMModels[0]
	}
	return ""
}

func (c Config) LLMEnabled() bool {
	return c.LLMKey != "" && c.LLMBaseURL != "" && c.ChatModel() != ""
}

func (c Config) MailGatewayLinked() bool { return c.MailToken != "" && c.MailURL != "" }

func (c Config) MailEnabled() bool { return c.MailGatewayLinked() && len(c.ContactTo) > 0 }

// ChatAvailable and MailAvailable gate the features that spend AI budget or send
// mail: without SSO anyone could call them, so they stay off until SSO is on.
func (c Config) ChatAvailable() bool { return c.LLMEnabled() && c.AuthEnabled() }

func (c Config) MailAvailable() bool { return c.MailEnabled() && c.AuthEnabled() }

func (c Config) hasEnv(name string) bool { return slices.Contains(c.envNames, name) }

func (c Config) envWithPrefix(prefix string) []string {
	var out []string
	for _, n := range c.envNames {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	return out
}

func normalizeLLMBase(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" {
		return ""
	}
	if !strings.HasSuffix(s, "/v1") {
		s += "/v1"
	}
	return s
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
