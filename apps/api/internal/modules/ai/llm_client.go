package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Providers a seller can pick. Both talk plain HTTPS+JSON, so no vendor SDK is linked in.
//
//	openai_compatible  POST {base}/chat/completions  — OpenAI, Azure OpenAI, Gemini's OpenAI endpoint, OpenRouter,
//	                   Groq, Together, Ollama, LM Studio, vLLM and anything else that speaks that protocol.
//	anthropic          POST {base}/v1/messages       — Claude.
const (
	LLMOpenAICompatible = "openai_compatible"
	LLMAnthropic        = "anthropic"
)

var (
	ErrLLMNotConfigured = errors.New("the language model is not configured")
	ErrLLMBadURL        = errors.New("the language model address is not allowed")
	ErrLLMAuth          = errors.New("the language model refused the API key")
	ErrLLMRateLimited   = errors.New("the language model is rate limited")
	ErrLLMUnreachable   = errors.New("the language model could not be reached")
	ErrLLMBadResponse   = errors.New("the language model returned an unusable answer")
)

// LLMConfig is one resolved connection. It holds the clear API key, so it is built per request and never logged.
type LLMConfig struct {
	Provider, BaseURL, Model, APIKey string
}

// llmCompleter sends one system+user prompt and returns the model's text. It is a field of LLMService so tests can
// replace the network.
type llmCompleter func(ctx context.Context, cfg LLMConfig, system, user string) (string, error)

const (
	llmMaxResponseBytes = 1 << 20
	llmRequestTimeout   = 60 * time.Second
	anthropicVersion    = "2023-06-01"
	defaultAnthropicURL = "https://api.anthropic.com"
)

// ValidateLLMBaseURL checks an endpoint an administrator typed. HTTPS is required; plain HTTP is accepted only outside
// production and only for a machine the developer runs (a local model server). Credentials, query strings and
// fragments are refused. The address is checked again at connection time (see llmHTTPClient) because a name can
// resolve to a private address after it was saved.
func ValidateLLMBaseURL(raw string, allowLocal bool) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" || len(raw) > 300 {
		return "", ErrLLMBadURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(u.Path) > 120 {
		return "", ErrLLMBadURL
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowLocal || !isLocalHost(u.Hostname()) {
			return "", ErrLLMBadURL
		}
	default:
		return "", ErrLLMBadURL
	}
	if !allowLocal {
		if ip := net.ParseIP(u.Hostname()); ip != nil && blockedLLMAddress(ip) {
			return "", ErrLLMBadURL
		}
		if isLocalHost(u.Hostname()) {
			return "", ErrLLMBadURL
		}
	}
	return raw, nil
}

func isLocalHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// blockedLLMAddress lists the places a server-side request must never go in production: this machine, the local
// network, link-local ranges (cloud metadata lives at 169.254.169.254) and multicast.
func blockedLLMAddress(ip net.IP) bool {
	return ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified()
}

// llmHTTPClient refuses redirects and, outside development, refuses to connect to a non-public address even when a
// public-looking name resolves to one.
func llmHTTPClient(allowLocal bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowLocal {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return ErrLLMBadURL
			}
			if blockedLLMAddress(net.ParseIP(host)) {
				return ErrLLMBadURL
			}
			return nil
		}
	}
	return &http.Client{
		Timeout: llmRequestTimeout,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			Proxy:                 nil, // a proxy would receive the key and could reach places the dialer check cannot see
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: llmRequestTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// newLLMCompleter returns the real network client.
func newLLMCompleter(allowLocal bool) llmCompleter {
	client := llmHTTPClient(allowLocal)
	return func(ctx context.Context, cfg LLMConfig, system, user string) (string, error) {
		base, err := ValidateLLMBaseURL(cfg.BaseURL, allowLocal)
		if err != nil {
			return "", err
		}
		var endpoint string
		var body []byte
		headers := map[string]string{"Content-Type": "application/json", "Accept": "application/json"}
		switch cfg.Provider {
		case LLMOpenAICompatible:
			endpoint = base
			if !strings.HasSuffix(endpoint, "/chat/completions") {
				endpoint += "/chat/completions"
			}
			if cfg.APIKey != "" {
				headers["Authorization"] = "Bearer " + cfg.APIKey
			}
			body, err = json.Marshal(map[string]any{
				"model": cfg.Model,
				"messages": []map[string]string{
					{"role": "system", "content": system},
					{"role": "user", "content": user},
				},
			})
		case LLMAnthropic:
			endpoint = base
			switch {
			case strings.HasSuffix(endpoint, "/v1/messages"):
			case strings.HasSuffix(endpoint, "/v1"):
				endpoint += "/messages"
			default:
				endpoint += "/v1/messages"
			}
			headers["x-api-key"] = cfg.APIKey
			headers["anthropic-version"] = anthropicVersion
			body, err = json.Marshal(map[string]any{
				"model":      cfg.Model,
				"max_tokens": 2048,
				"system":     system,
				"messages":   []map[string]string{{"role": "user", "content": user}},
			})
		default:
			return "", ErrLLMNotConfigured
		}
		if err != nil {
			return "", err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return "", ErrLLMBadURL
		}
		for k, v := range headers {
			request.Header.Set(k, v)
		}
		response, err := client.Do(request)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return "", err
			}
			return "", ErrLLMUnreachable
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(response.Body, llmMaxResponseBytes))
		if err != nil {
			return "", ErrLLMUnreachable
		}
		switch {
		case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
			return "", ErrLLMAuth
		case response.StatusCode == http.StatusTooManyRequests:
			return "", ErrLLMRateLimited
		case response.StatusCode < 200 || response.StatusCode > 299:
			return "", fmt.Errorf("%w: status %d", ErrLLMUnreachable, response.StatusCode)
		}
		return extractLLMText(cfg.Provider, raw)
	}
}

// extractLLMText pulls the answer text out of either response shape.
func extractLLMText(provider string, raw []byte) (string, error) {
	switch provider {
	case LLMAnthropic:
		var parsed struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &parsed) != nil {
			return "", ErrLLMBadResponse
		}
		var out strings.Builder
		for _, block := range parsed.Content {
			if block.Type == "text" {
				out.WriteString(block.Text)
			}
		}
		if strings.TrimSpace(out.String()) == "" {
			return "", ErrLLMBadResponse
		}
		return out.String(), nil
	default:
		var parsed struct {
			Choices []struct {
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(raw, &parsed) != nil || len(parsed.Choices) == 0 {
			return "", ErrLLMBadResponse
		}
		content := parsed.Choices[0].Message.Content
		var text string
		if json.Unmarshal(content, &text) == nil && strings.TrimSpace(text) != "" {
			return text, nil
		}
		// Some servers return a list of parts.
		var parts []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(content, &parts) == nil {
			var out strings.Builder
			for _, part := range parts {
				out.WriteString(part.Text)
			}
			if strings.TrimSpace(out.String()) != "" {
				return out.String(), nil
			}
		}
		return "", ErrLLMBadResponse
	}
}
