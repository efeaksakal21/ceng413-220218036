package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxChatTurns    = 12
	maxChatMsgChars = 4000
)

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// handleChatAPI proxies a short conversation to the VibeHub AI gateway
// (OpenAI-compatible). The key stays server-side.
func (a *App) handleChatAPI(w http.ResponseWriter, r *http.Request) {
	lang := detectLang(w, r)
	if !a.cfg.LLMEnabled() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": translate(lang, "chat.notconf")})
		return
	}
	if !a.cfg.ChatAvailable() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": translate(lang, "chat.needsso")})
		return
	}
	// Requiring JSON blocks simple cross-site form posts (CORS preflight needed).
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected application/json"})
		return
	}

	var in struct {
		Messages []chatMsg `json:"messages"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	msgs := sanitizeChat(in.Messages)
	if len(msgs) == 0 || msgs[len(msgs)-1].Role != "user" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}

	reply, status := a.callLLM(r.Context(), append([]chatMsg{{Role: "system", Content: translate(lang, "chat.system")}}, msgs...))
	switch {
	case status == http.StatusOK:
		writeJSON(w, http.StatusOK, map[string]string{"reply": reply})
	case status == http.StatusTooManyRequests:
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": translate(lang, "chat.busy")})
	default:
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": translate(lang, "chat.error")})
	}
}

func sanitizeChat(in []chatMsg) []chatMsg {
	var out []chatMsg
	for _, m := range in {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		c := strings.TrimSpace(m.Content)
		if c == "" {
			continue
		}
		if utf8.RuneCountInString(c) > maxChatMsgChars {
			c = string([]rune(c)[:maxChatMsgChars])
		}
		out = append(out, chatMsg{Role: m.Role, Content: c})
	}
	if len(out) > maxChatTurns {
		out = out[len(out)-maxChatTurns:]
	}
	return out
}

func (a *App) callLLM(ctx context.Context, msgs []chatMsg) (string, int) {
	model := a.cfg.ChatModel()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	body, _ := json.Marshal(map[string]any{"model": model, "messages": msgs, "max_tokens": 800})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.LLMBaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", http.StatusInternalServerError
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.LLMKey)

	resp, err := a.client.Do(req)
	if err != nil {
		slog.Warn("llm request failed", "model", model, "err", err.Error())
		return "", http.StatusBadGateway
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Log status and model only, never the key or the prompt.
		slog.Warn("llm gateway error", "status", resp.StatusCode, "model", model)
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return "", resp.StatusCode
	}
	var out struct {
		Choices []struct {
			Message chatMsg `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || len(out.Choices) == 0 {
		slog.Warn("llm response unreadable", "model", model)
		return "", http.StatusBadGateway
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), http.StatusOK
}
