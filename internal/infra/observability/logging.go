package observability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"go.elastic.co/ecszap"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

// Config configures the ECS Zap logger and OpenTelemetry context owner.
type Config struct {
	Service     string
	Version     string
	SHA         string
	Environment string
	Node        string
	Level       string
	Output      io.Writer
}

// Runtime owns the configured ECS Zap logger and W3C Trace Context provider.
type Runtime struct {
	logger     *zap.Logger
	tracer     trace.Tracer
	propagator propagation.TextMapPropagator
	tp         *sdktrace.TracerProvider
}

// New initializes a native Zap + official ecszap logger wrapped with a strict
// redaction policy core and a no-export OpenTelemetry W3C Trace Context owner.
func New(cfg Config) *Runtime {
	if cfg.Service == "" {
		cfg.Service = "llm2zeta"
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.SHA == "" {
		cfg.SHA = "dev"
	}
	if cfg.Environment == "" {
		cfg.Environment = "local"
	}
	if cfg.Node == "" {
		cfg.Node, _ = os.Hostname()
	}
	if cfg.Output == nil {
		cfg.Output = os.Stderr
	}

	level := zapcore.InfoLevel
	if raw := strings.TrimSpace(cfg.Level); raw != "" {
		_ = level.UnmarshalText([]byte(raw))
	}

	baseCore := ecszap.NewCore(
		ecszap.NewDefaultEncoderConfig(),
		zapcore.Lock(zapcore.AddSync(cfg.Output)),
		level,
	)
	logger := zap.New(&redactingCore{Core: baseCore}, zap.AddCaller()).
		Named(cfg.Service).
		With(
			zap.String("service.name", cfg.Service),
			zap.String("service.version", cfg.Version),
			zap.String("service.environment", cfg.Environment),
			zap.String("service.node.name", cfg.Node),
			zap.String("event.dataset", cfg.Service),
			zap.String("labels.commit_sha", cfg.SHA),
		)

	// Keep TracerProvider and TextMapPropagator strictly instance-scoped so
	// embedding pkg/llm2zeta never mutates a host application's global OTel config.
	tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.NeverSample()))
	prop := propagation.TraceContext{}

	return &Runtime{
		logger:     logger,
		tracer:     tp.Tracer(cfg.Service),
		propagator: prop,
		tp:         tp,
	}
}

// Logger returns the underlying redacted Zap logger.
func (r *Runtime) Logger() *zap.Logger {
	return r.logger
}

// Shutdown flushes logger buffers and shuts down the tracer provider.
func (r *Runtime) Shutdown(ctx context.Context) {
	if r == nil {
		return
	}
	if r.tp != nil {
		_ = r.tp.Shutdown(ctx)
	}
	if r.logger != nil {
		_ = r.logger.Sync()
	}
}

// LogLifecycle emits a safe service lifecycle event.
func (r *Runtime) LogLifecycle(action string, fields ...zap.Field) {
	if r == nil || r.logger == nil {
		return
	}
	all := make([]zap.Field, 0, len(fields)+2)
	all = append(all, zap.String("event.action", action), zap.String("event.outcome", "success"))
	all = append(all, fields...)
	r.logger.Info(action, all...)
}

// LogLifecycleFailure emits a safe service lifecycle failure event without
// exposing raw error text.
func (r *Runtime) LogLifecycleFailure(action string, err error, fields ...zap.Field) {
	if r == nil || r.logger == nil {
		return
	}
	all := make([]zap.Field, 0, len(fields)+3)
	all = append(all,
		zap.String("event.action", action),
		zap.String("event.outcome", "failure"),
		zap.String("error.fingerprint", FingerprintError(err)),
	)
	all = append(all, fields...)
	r.logger.Warn(action, all...)
}

// StartServerSpan extracts W3C trace headers and starts a server span.
func (r *Runtime) StartServerSpan(ctx context.Context, name string, headers http.Header) (context.Context, func()) {
	if r == nil || r.tracer == nil {
		return ctx, func() {}
	}
	if headers != nil {
		ctx = r.propagator.Extract(ctx, propagation.HeaderCarrier(headers))
	}
	ctx, span := r.tracer.Start(ctx, name, trace.WithSpanKind(trace.SpanKindServer))
	return ctx, func() { span.End() }
}

// StartClientSpan starts a client span and injects W3C trace headers.
func (r *Runtime) StartClientSpan(ctx context.Context, name string, headers http.Header) (context.Context, func()) {
	if r == nil || r.tracer == nil {
		return ctx, func() {}
	}
	ctx, span := r.tracer.Start(ctx, name, trace.WithSpanKind(trace.SpanKindClient))
	if headers != nil {
		r.propagator.Inject(ctx, propagation.HeaderCarrier(headers))
	}
	return ctx, func() { span.End() }
}

// RecordCompletion implements domain.Observer.
func (r *Runtime) RecordCompletion(ctx context.Context, ev domain.CompletionEvent) {
	if r == nil || r.logger == nil {
		return
	}
	fields := append(traceFields(ctx),
		zap.String("event.action", "completion"),
		zap.String("event.outcome", ev.Outcome),
		zap.Int64("event.duration", ev.Duration.Nanoseconds()),
		zap.String("custom.request_id", ev.RequestID),
		zap.String("custom.upstream.protocol", string(ev.Protocol)),
		zap.String("custom.prompt.mode", string(ev.PromptMode)),
		zap.String("custom.model", ev.Model),
		zap.Int("custom.prompt.bytes", ev.PromptBytes),
		zap.Int("custom.output.bytes", ev.OutputBytes),
		zap.Int("custom.tokens.prompt", ev.PromptTokens),
		zap.Int("custom.tokens.completion", ev.CompletionTokens),
		zap.Int("custom.tokens.cache_read", ev.CacheReadTokens),
		zap.Int("custom.tokens.cache_creation", ev.CacheCreationTokens),
	)
	if ev.UpstreamStatus > 0 {
		fields = append(fields, zap.Int("custom.upstream.http_status", ev.UpstreamStatus))
	}
	if ev.ErrorCode != "" {
		fields = append(fields, zap.String("error.code", string(ev.ErrorCode)))
	}
	if ev.Cause != nil {
		fields = append(fields, zap.String("error.fingerprint", FingerprintError(ev.Cause)))
	}
	if ev.Outcome == "failure" && ev.ErrorCode != domain.CodeCanceled {
		r.logger.Warn("completion failed", fields...)
		return
	}
	r.logger.Info("completion finished", fields...)
}

// RecordUpstreamCall implements domain.Observer.
func (r *Runtime) RecordUpstreamCall(ctx context.Context, ev domain.UpstreamCallEvent) {
	if r == nil || r.logger == nil {
		return
	}
	fields := append(traceFields(ctx),
		zap.String("event.action", "upstream-call"),
		zap.String("event.outcome", ev.Outcome),
		zap.Int64("event.duration", ev.TotalLatency.Nanoseconds()),
		zap.Int64("custom.upstream.headers_duration", ev.HeadersLatency.Nanoseconds()),
		zap.String("custom.request_id", ev.RequestID),
		zap.String("custom.upstream.protocol", string(ev.Protocol)),
		zap.String("custom.model", ev.Model),
		zap.Int("http.response.status_code", ev.HTTPStatus),
		zap.Int("custom.tokens.prompt", ev.PromptTokens),
		zap.Int("custom.tokens.completion", ev.CompletionTokens),
		zap.Int("custom.tokens.cache_read", ev.CacheReadTokens),
		zap.Int("custom.tokens.cache_creation", ev.CacheCreationTokens),
	)
	if ev.ErrorCode != "" {
		fields = append(fields, zap.String("error.code", string(ev.ErrorCode)))
	}
	if ev.Cause != nil {
		fields = append(fields, zap.String("error.fingerprint", FingerprintError(ev.Cause)))
	}
	if ev.Outcome == "failure" && ev.ErrorCode != domain.CodeCanceled {
		r.logger.Warn("upstream call failed", fields...)
		return
	}
	r.logger.Debug("upstream call finished", fields...)
}

// RecordHTTPRequest implements domain.Observer.
func (r *Runtime) RecordHTTPRequest(ctx context.Context, ev domain.HTTPRequestEvent) {
	if r == nil || r.logger == nil {
		return
	}
	// Suppress fast healthy probe noise at info level (aligned with teamie).
	isFastHealth := (ev.Route == "/healthz" || ev.Route == "/readyz") &&
		ev.Status >= 200 && ev.Status < 300 && !ev.Panic && ev.Duration < time.Second

	fields := append(traceFields(ctx),
		zap.String("event.action", "http-request"),
		zap.String("event.outcome", httpOutcome(ev.Status, ev.Panic)),
		zap.Int64("event.duration", ev.Duration.Nanoseconds()),
		zap.String("custom.request_id", ev.RequestID),
		zap.String("custom.http.route", ev.Route),
		zap.String("http.request.method", ev.Method),
		zap.Int("http.response.status_code", ev.Status),
		zap.Int("http.response.body.bytes", ev.ResponseBytes),
	)
	if ev.ErrorCode != "" {
		fields = append(fields, zap.String("error.code", string(ev.ErrorCode)))
	}
	if ev.Panic {
		r.logger.Error("http handler panicked", fields...)
		return
	}
	if isFastHealth {
		r.logger.Debug("http request completed", fields...)
		return
	}
	if ev.Status >= 500 {
		r.logger.Warn("http request failed", fields...)
		return
	}
	r.logger.Info("http request completed", fields...)
}

func httpOutcome(status int, panicked bool) string {
	if panicked || status >= 400 {
		return "failure"
	}
	return "success"
}

func traceFields(ctx context.Context) []zap.Field {
	if ctx == nil {
		return nil
	}
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []zap.Field{
		zap.String("trace.id", sc.TraceID().String()),
		zap.String("span.id", sc.SpanID().String()),
	}
}

// FingerprintError hashes untrusted error text into a short deterministic digest
// so private inputs echoed by upstream/transport errors never enter logs.
func FingerprintError(err error) string {
	if err == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(err.Error()))
	return hex.EncodeToString(sum[:8])
}

// redactingCore enforces secret and content redaction at the Zap core boundary.
type redactingCore struct {
	zapcore.Core
}

func (c *redactingCore) With(fields []zapcore.Field) zapcore.Core {
	return &redactingCore{Core: c.Core.With(sanitizeFields(fields))}
}

func (c *redactingCore) Check(entry zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(entry.Level) {
		return ce.AddCore(entry, c)
	}
	return ce
}

func (c *redactingCore) Write(entry zapcore.Entry, fields []zapcore.Field) error {
	return c.Core.Write(entry, sanitizeFields(fields))
}

var forbiddenKeySubstrings = []string{
	"prompt",
	"completion",
	"excerpt",
	"events",
	"api_key",
	"apikey",
	"authorization",
	"x-api-key",
	"secret",
	"password",
	"token_value",
	"credential",
	"upstream_url",
	"provider_url",
	"raw_body",
	"headers",
}

func sanitizeFields(fields []zapcore.Field) []zapcore.Field {
	if len(fields) == 0 {
		return fields
	}
	out := make([]zapcore.Field, len(fields))
	for i, f := range fields {
		if isForbiddenKey(f.Key) {
			out[i] = zap.String(f.Key, "[REDACTED]")
			continue
		}
		if f.Type == zapcore.ErrorType {
			if errVal, ok := f.Interface.(error); ok && errVal != nil {
				out[i] = zap.String(f.Key, "[REDACTED_ERROR:"+FingerprintError(errVal)+"]")
			} else {
				out[i] = zap.String(f.Key, "[REDACTED_ERROR]")
			}
			continue
		}
		if f.Type == zapcore.ReflectType || f.Type == zapcore.ObjectMarshalerType || f.Type == zapcore.ArrayMarshalerType {
			out[i] = zap.String(f.Key, "[REDACTED_OBJECT]")
			continue
		}
		out[i] = f
	}
	return out
}

func isForbiddenKey(key string) bool {
	lk := strings.ToLower(key)
	// Allowlist safe numeric/classification telemetry keys.
	switch lk {
	case "custom.prompt.mode", "custom.prompt.bytes", "custom.tokens.prompt", "custom.tokens.completion", "custom.tokens.cache_read", "custom.tokens.cache_creation":
		return false
	}
	for _, bad := range forbiddenKeySubstrings {
		if strings.Contains(lk, bad) {
			return true
		}
	}
	return false
}
