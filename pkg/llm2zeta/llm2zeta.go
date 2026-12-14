// Package llm2zeta exposes an embeddable Go HTTP handler, standalone server,
// and Zeta1 prompt helpers for bridging Zed's /v1/completions Edit Prediction
// requests to upstream /v1/completions, /v1/messages, /v1/responses, or
// /v1/chat/completions LLM endpoints.
package llm2zeta

import (
	"context"
	"net/http"
	"time"

	httpadapter "github.com/zzqDeco/llm2zeta/internal/adapter/http"
	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/observability"
	"github.com/zzqDeco/llm2zeta/internal/infra/upstream"
)

// Protocol identifies the upstream LLM wire protocol.
type Protocol string

const (
	ProtocolCompletions     Protocol = "completions"
	ProtocolMessages        Protocol = "messages"
	ProtocolResponses       Protocol = "responses"
	ProtocolChatCompletions Protocol = "chat_completions"
)

// AuthMode configures how upstream credentials are sent.
type AuthMode string

const (
	AuthAuto    AuthMode = "auto"
	AuthBearer  AuthMode = "bearer"
	AuthXAPIKey AuthMode = "x-api-key"
	AuthNone    AuthMode = "none"
)

// Config configures an embedded llm2zeta Handler or Server.
type Config struct {
	ListenAddr           string
	InboundAPIKey        string
	Protocol             Protocol
	UpstreamURL          string
	Model                string
	ForceModel           bool
	APIKey               string
	AuthMode             AuthMode
	AnthropicVersion     string
	ExtraHeaders         map[string]string
	SystemPrompt         string
	DefaultMaxTokens     int
	MaxAllowedTokens     int
	Temperature          *float64
	DisableThinking      *bool
	ReasoningEffort      string
	UpstreamTimeout      time.Duration
	MaxConcurrency       int
	MaxBodyBytes         int64
	DrainGrace           time.Duration
	AllowPrivateUpstream bool
	HTTPClient           *http.Client
	EnableECSLogging     bool
	LogLevel             string
	Version              string
	SHA                  string
}

// Server wraps an embeddable net/http server with graceful readiness drain.
type Server struct {
	inner *httpadapter.Server
	obs   *observability.Runtime
}

// ManagedHandler wraps an http.Handler together with a Shutdown hook that
// flushes optional ECS logging and tracer resources when embedding llm2zeta.
type ManagedHandler struct {
	http.Handler
	obs *observability.Runtime
}

// Shutdown flushes optional observability resources owned by this handler.
func (m *ManagedHandler) Shutdown(ctx context.Context) error {
	if m != nil && m.obs != nil {
		m.obs.Shutdown(ctx)
	}
	return nil
}

// NewHandler constructs a standard net/http.Handler serving /v1/completions,
// /healthz, /readyz, and /version.
func NewHandler(cfg Config) (http.Handler, error) {
	return NewManagedHandler(cfg)
}

// NewManagedHandler constructs a ManagedHandler whose Shutdown method cleanly
// flushes logger and tracer resources when EnableECSLogging is true.
func NewManagedHandler(cfg Config) (*ManagedHandler, error) {
	h, obs, err := buildHandler(cfg)
	if err != nil {
		return nil, err
	}
	return &ManagedHandler{Handler: h, obs: obs}, nil
}

// NewServer constructs a standalone HTTP server ready for ListenAndServe.
func NewServer(cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:8787"
	}
	h, obs, err := buildHandler(cfg)
	if err != nil {
		return nil, err
	}
	drain := cfg.DrainGrace
	if drain == 0 {
		drain = 2 * time.Second
	}
	return &Server{
		inner: httpadapter.NewServer(cfg.ListenAddr, h, drain, cfg.UpstreamTimeout+15*time.Second),
		obs:   obs,
	}, nil
}

// ListenAndServe starts the server and blocks until ctx is canceled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	if s.obs != nil {
		defer func() {
			shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			s.obs.Shutdown(shutCtx)
		}()
	}
	return s.inner.ListenAndServe(ctx)
}

func buildHandler(cfg Config) (*httpadapter.Handler, *observability.Runtime, error) {
	proto, err := domain.ParseProtocol(string(cfg.Protocol))
	if err != nil {
		return nil, nil, err
	}
	authMode, err := domain.ParseAuthMode(string(cfg.AuthMode))
	if err != nil {
		return nil, nil, err
	}

	var obs *observability.Runtime
	var observer domain.Observer = domain.NoopObserver{}
	var propagator domain.TracePropagator = domain.NoopTracePropagator{}
	if cfg.EnableECSLogging {
		obs = observability.New(observability.Config{
			Service: "llm2zeta",
			Version: cfg.Version,
			SHA:     cfg.SHA,
			Level:   cfg.LogLevel,
		})
		observer = obs
		propagator = obs
	}

	upClient, err := upstream.NewClient(upstream.Config{
		Protocol:             proto,
		EndpointURL:          cfg.UpstreamURL,
		APIKey:               cfg.APIKey,
		AuthMode:             authMode,
		AnthropicVersion:     cfg.AnthropicVersion,
		ExtraHeaders:         cfg.ExtraHeaders,
		AllowPrivateUpstream: cfg.AllowPrivateUpstream,
		MaxIdleConnsPerHost:  cfg.MaxConcurrency * 2,
		HTTPClient:           cfg.HTTPClient,
		Observer:             observer,
		Propagator:           propagator,
	})
	if err != nil {
		return nil, nil, err
	}

	disableThinking := true
	if cfg.DisableThinking != nil {
		disableThinking = *cfg.DisableThinking
	}

	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:       cfg.Model,
		ForceModel:         cfg.ForceModel,
		DefaultMaxTokens:   cfg.DefaultMaxTokens,
		MaxAllowedTokens:   cfg.MaxAllowedTokens,
		DefaultTemperature: cfg.Temperature,
		DisableThinking:    disableThinking,
		ReasoningEffort:    cfg.ReasoningEffort,
		SystemPrompt:       cfg.SystemPrompt,
		UpstreamTimeout:    cfg.UpstreamTimeout,
		MaxConcurrency:     cfg.MaxConcurrency,
	}, upClient, observer, domain.SystemClock{}, nil)
	if err != nil {
		return nil, nil, err
	}

	handler := httpadapter.NewHandler(httpadapter.Config{
		InboundAPIKey: cfg.InboundAPIKey,
		MaxBodyBytes:  cfg.MaxBodyBytes,
		Version:       cfg.Version,
		SHA:           cfg.SHA,
		Protocol:      proto,
		Model:         cfg.Model,
	}, svc, observer, propagator)
	return handler, obs, nil
}
