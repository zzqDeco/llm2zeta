package domain

import (
	"context"
	"net/http"
	"time"
)

// UpstreamClient is the outbound port implemented by concrete protocol adapters.
type UpstreamClient interface {
	Protocol() Protocol
	Complete(ctx context.Context, req UpstreamRequest) (UpstreamResponse, error)
}

// CompletionEvent contains strictly safe, non-sensitive observability metadata
// for one end-to-end completion request.
type CompletionEvent struct {
	RequestID        string
	Protocol         Protocol
	PromptMode       PromptMode
	Model            string
	PromptBytes      int
	OutputBytes      int
	PromptTokens        int
	CompletionTokens    int
	CacheReadTokens     int
	CacheCreationTokens int
	Duration            time.Duration
	Outcome          string
	ErrorCode        ErrorCode
	UpstreamStatus   int
	Cause            error
}

// UpstreamCallEvent contains strictly safe metadata for one outbound HTTP call.
type UpstreamCallEvent struct {
	RequestID        string
	Protocol         Protocol
	Model            string
	HTTPStatus       int
	HeadersLatency   time.Duration
	TotalLatency     time.Duration
	PromptTokens        int
	CompletionTokens    int
	CacheReadTokens     int
	CacheCreationTokens int
	Outcome             string
	ErrorCode        ErrorCode
	Cause            error
}

// HTTPRequestEvent contains safe boundary metadata for one inbound HTTP request.
type HTTPRequestEvent struct {
	RequestID     string
	Route         string
	Method        string
	Status        int
	ResponseBytes int
	Duration      time.Duration
	ErrorCode     ErrorCode
	Panic         bool
}

// Observer receives safe, redacted domain telemetry events.
type Observer interface {
	RecordCompletion(ctx context.Context, event CompletionEvent)
	RecordUpstreamCall(ctx context.Context, event UpstreamCallEvent)
	RecordHTTPRequest(ctx context.Context, event HTTPRequestEvent)
}

// TracePropagator extracts and injects W3C trace headers without coupling
// domain or adapters to OpenTelemetry packages.
type TracePropagator interface {
	StartServerSpan(ctx context.Context, name string, headers http.Header) (context.Context, func())
	StartClientSpan(ctx context.Context, name string, headers http.Header) (context.Context, func())
}

// NoopObserver is a safe default Observer used when no logger is wired.
type NoopObserver struct{}

func (NoopObserver) RecordCompletion(context.Context, CompletionEvent)     {}
func (NoopObserver) RecordUpstreamCall(context.Context, UpstreamCallEvent) {}
func (NoopObserver) RecordHTTPRequest(context.Context, HTTPRequestEvent)   {}

// NoopTracePropagator is a safe default TracePropagator.
type NoopTracePropagator struct{}

func (NoopTracePropagator) StartServerSpan(ctx context.Context, _ string, _ http.Header) (context.Context, func()) {
	return ctx, func() {}
}

func (NoopTracePropagator) StartClientSpan(ctx context.Context, _ string, _ http.Header) (context.Context, func()) {
	return ctx, func() {}
}

// Clock provides current wall time for deterministic testing.
type Clock interface {
	Now() time.Time
}

// SystemClock implements Clock using time.Now.
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

// IDGenerator creates opaque request identifiers.
type IDGenerator interface {
	NewID() string
}
