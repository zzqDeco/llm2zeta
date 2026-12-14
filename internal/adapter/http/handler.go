package httpadapter

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
)

// Config configures the inbound HTTP adapter.
type Config struct {
	InboundAPIKey string
	MaxBodyBytes  int64
	Version       string
	SHA           string
	Protocol      domain.Protocol
	Model         string
}

// Handler serves Zed /v1/completions requests and operational health endpoints.
type Handler struct {
	cfg        Config
	service    *app.CompletionService
	observer   domain.Observer
	propagator domain.TracePropagator
	draining   atomic.Bool
	mux        *http.ServeMux
}

// NewHandler constructs an http.Handler wired to CompletionService.
func NewHandler(
	cfg Config,
	service *app.CompletionService,
	observer domain.Observer,
	propagator domain.TracePropagator,
) *Handler {
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = 2 * 1024 * 1024
	}
	if observer == nil {
		observer = domain.NoopObserver{}
	}
	if propagator == nil {
		propagator = domain.NoopTracePropagator{}
	}

	h := &Handler{
		cfg:        cfg,
		service:    service,
		observer:   observer,
		propagator: propagator,
		mux:        http.NewServeMux(),
	}

	h.mux.HandleFunc("POST /v1/completions", h.wrapRoute("/v1/completions", true, h.handleCompletions))
	h.mux.HandleFunc("POST /completions", h.wrapRoute("/completions", true, h.handleCompletions))
	h.mux.HandleFunc("GET /healthz", h.wrapRoute("/healthz", false, h.handleHealthz))
	h.mux.HandleFunc("GET /readyz", h.wrapRoute("/readyz", false, h.handleReadyz))
	h.mux.HandleFunc("GET /version", h.wrapRoute("/version", false, h.handleVersion))

	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// SetDraining flips /readyz to 503 immediately while allowing in-flight requests to finish.
func (h *Handler) SetDraining(v bool) {
	h.draining.Store(v)
}

type rawCompletionRequest struct {
	Model       string          `json:"model"`
	Prompt      string          `json:"prompt"`
	MaxTokens   int             `json:"max_tokens"`
	Temperature *float64        `json:"temperature"`
	Stop        json.RawMessage `json:"stop"`
	Stream      bool            `json:"stream"`
}

type rawCompletionResponse struct {
	ID      string                `json:"id"`
	Object  string                `json:"object"`
	Created int64                 `json:"created"`
	Model   string                `json:"model"`
	Choices []rawCompletionChoice `json:"choices"`
	Usage   rawCompletionUsage    `json:"usage"`
}

type rawCompletionChoice struct {
	Text         string `json:"text"`
	Index        int    `json:"index"`
	FinishReason string `json:"finish_reason,omitempty"`
}

type rawCompletionUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (h *Handler) handleCompletions(w http.ResponseWriter, r *http.Request, reqID string) domain.ErrorCode {
	body, err := readBoundedBody(r, h.cfg.MaxBodyBytes)
	if err != nil {
		_, code := writeDomainError(w, err)
		return code
	}

	var req rawCompletionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		_, code := writeDomainError(w, domain.NewInvalidRequestError("invalid JSON request body", err))
		return code
	}
	if req.Stream {
		_, code := writeDomainError(w, domain.NewInvalidRequestError("streaming completions are not supported", nil))
		return code
	}

	stopTokens, err := parseStopField(req.Stop)
	if err != nil {
		_, code := writeDomainError(w, domain.NewInvalidRequestError("stop must be a string or array of strings", err))
		return code
	}

	res, err := h.service.Complete(r.Context(), domain.CompletionRequest{
		RequestID:   reqID,
		Model:       req.Model,
		Prompt:      req.Prompt,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stop:        stopTokens,
	})
	if err != nil {
		_, code := writeDomainError(w, err)
		return code
	}

	writeJSON(w, http.StatusOK, rawCompletionResponse{
		ID:      res.ID,
		Object:  "text_completion",
		Created: res.Created,
		Model:   res.Model,
		Choices: []rawCompletionChoice{
			{
				Text:         res.Text,
				Index:        0,
				FinishReason: res.FinishReason,
			},
		},
		Usage: rawCompletionUsage{
			PromptTokens:     res.Usage.PromptTokens,
			CompletionTokens: res.Usage.CompletionTokens,
			TotalTokens:      res.Usage.TotalTokens,
		},
	})
	return ""
}

func (h *Handler) handleHealthz(w http.ResponseWriter, _ *http.Request, _ string) domain.ErrorCode {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	return ""
}

func (h *Handler) handleReadyz(w http.ResponseWriter, _ *http.Request, _ string) domain.ErrorCode {
	if h.draining.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return "draining"
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	return ""
}

func (h *Handler) handleVersion(w http.ResponseWriter, _ *http.Request, _ string) domain.ErrorCode {
	writeJSON(w, http.StatusOK, map[string]string{
		"version":  h.cfg.Version,
		"sha":      h.cfg.SHA,
		"protocol": string(h.cfg.Protocol),
		"model":    h.cfg.Model,
	})
	return ""
}

// parseStopField accepts OpenAI's polymorphic stop field: null, string, or []string.
func parseStopField(raw json.RawMessage) ([]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "\"") {
		var single string
		if err := json.Unmarshal(raw, &single); err != nil {
			return nil, err
		}
		if single == "" {
			return nil, nil
		}
		return []string{single}, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}
