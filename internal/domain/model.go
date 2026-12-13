package domain

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Protocol identifies the upstream LLM wire protocol.
type Protocol string

const (
	ProtocolCompletions     Protocol = "completions"
	ProtocolMessages        Protocol = "messages"
	ProtocolResponses       Protocol = "responses"
	ProtocolChatCompletions Protocol = "chat_completions"
)

// ParseProtocol parses and normalizes a protocol name.
func ParseProtocol(raw string) (Protocol, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completions", "completion", "openai_completions":
		return ProtocolCompletions, nil
	case "messages", "anthropic", "anthropic_messages":
		return ProtocolMessages, nil
	case "responses", "openai_responses":
		return ProtocolResponses, nil
	case "chat_completions", "chat", "openai_chat", "chat-completions":
		return ProtocolChatCompletions, nil
	default:
		return "", NewConfigInvalidError(
			fmt.Sprintf("unsupported upstream protocol %q (expected completions, messages, responses, or chat_completions)", raw),
			nil,
		)
	}
}

func (p Protocol) Valid() bool {
	switch p {
	case ProtocolCompletions, ProtocolMessages, ProtocolResponses, ProtocolChatCompletions:
		return true
	default:
		return false
	}
}

// UsesInstructionPrompt reports whether this upstream protocol uses a
// system+user instruction prompt instead of raw completion continuation.
func (p Protocol) UsesInstructionPrompt() bool {
	return p != ProtocolCompletions
}

func (p Protocol) resourceSuffix() string {
	switch p {
	case ProtocolCompletions:
		return "/completions"
	case ProtocolMessages:
		return "/messages"
	case ProtocolResponses:
		return "/responses"
	case ProtocolChatCompletions:
		return "/chat/completions"
	default:
		return ""
	}
}

// AuthMode configures how API keys are sent to the upstream provider.
type AuthMode string

const (
	AuthAuto    AuthMode = "auto"
	AuthBearer  AuthMode = "bearer"
	AuthXAPIKey AuthMode = "x-api-key"
	AuthNone    AuthMode = "none"
)

func ParseAuthMode(raw string) (AuthMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return AuthAuto, nil
	case "bearer":
		return AuthBearer, nil
	case "x-api-key", "x_api_key", "anthropic":
		return AuthXAPIKey, nil
	case "none":
		return AuthNone, nil
	default:
		return "", NewConfigInvalidError(fmt.Sprintf("unsupported auth mode %q", raw), nil)
	}
}

// PromptMode classifies how the inbound completion prompt was interpreted.
type PromptMode string

const (
	PromptModeZeta1 PromptMode = "zeta1"
	PromptModeRaw   PromptMode = "raw"
)

// CompletionRequest is the normalized inbound Zed /v1/completions command.
type CompletionRequest struct {
	RequestID   string
	Model       string
	Prompt      string
	MaxTokens   int
	Temperature *float64
	Stop        []string
}

// Usage captures token accounting returned by the upstream provider.
type Usage struct {
	PromptTokens        int
	CompletionTokens    int
	TotalTokens         int
	CacheReadTokens     int
	CacheCreationTokens int
}

// CompletionResult is the cleaned completion ready to return to Zed.
type CompletionResult struct {
	ID           string
	Model        string
	Text         string
	FinishReason string
	Usage        Usage
	PromptMode   PromptMode
	Created      int64
}

// UpstreamRequest is the protocol-agnostic outbound inference payload.
type UpstreamRequest struct {
	RequestID       string
	Model           string
	RawPrompt       string
	SystemPrompt    string
	UserPrompt      string
	MaxTokens       int
	Temperature     *float64
	Stop            []string
	DisableThinking bool
	ReasoningEffort string
	PromptMode      PromptMode
}

// UpstreamResponse is the raw text and metadata returned by an upstream adapter.
type UpstreamResponse struct {
	ID             string
	Model          string
	Text           string
	FinishReason   string
	Usage          Usage
	HTTPStatus     int
	HeadersLatency time.Duration
	TotalLatency   time.Duration
}

// ResolveEndpointURL resolves either a full endpoint URL or a base URL into
// the canonical endpoint URL for protocol without duplicating version segments.
func ResolveEndpointURL(rawURL string, protocol Protocol) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", NewConfigInvalidError("upstream URL is required", nil)
	}
	if !protocol.Valid() {
		return "", NewConfigInvalidError("invalid upstream protocol", nil)
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", NewConfigInvalidError("invalid upstream URL", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", NewConfigInvalidError("upstream URL must use http or https scheme", nil)
	}
	if parsed.Host == "" {
		return "", NewConfigInvalidError("upstream URL must include a host", nil)
	}
	if parsed.User != nil {
		return "", NewConfigInvalidError("upstream URL must not embed credentials", nil)
	}

	suffix := protocol.resourceSuffix()
	cleanPath := strings.TrimRight(parsed.Path, "/")

	// Already points directly to the target resource endpoint.
	if strings.HasSuffix(cleanPath, suffix) {
		parsed.Path = cleanPath
		return parsed.String(), nil
	}

	// If the path already ends with a version segment (e.g. /v1, /v2, /v3),
	// append only the resource suffix; otherwise append /v1 + suffix.
	if hasTrailingVersionSegment(cleanPath) {
		parsed.Path = cleanPath + suffix
	} else {
		parsed.Path = cleanPath + "/v1" + suffix
	}
	return parsed.String(), nil
}

func hasTrailingVersionSegment(path string) bool {
	if path == "" {
		return false
	}
	idx := strings.LastIndexByte(path, '/')
	seg := path[idx+1:]
	if len(seg) < 2 || (seg[0] != 'v' && seg[0] != 'V') {
		return false
	}
	for i := 1; i < len(seg); i++ {
		if seg[i] < '0' || seg[i] > '9' {
			return false
		}
	}
	return true
}
