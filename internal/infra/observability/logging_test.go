package observability_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.uber.org/zap"

	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/observability"
)

func TestECSZapLoggingAndStrictRedaction(t *testing.T) {
	prevGlobalTP := otel.GetTracerProvider()
	var buf bytes.Buffer
	rt := observability.New(observability.Config{
		Service: "llm2zeta",
		Version: "0.1.0",
		SHA:     "abcdef123456",
		Level:   "debug",
		Output:  &buf,
	})
	defer rt.Shutdown(context.Background())

	if otel.GetTracerProvider() != prevGlobalTP {
		t.Fatalf("observability.New must not mutate global OpenTelemetry TracerProvider")
	}

	hdr := http.Header{}
	hdr.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00")
	ctx, end := rt.StartServerSpan(context.Background(), "POST /v1/completions", hdr)

	secretKey := "sk-super-secret-value-12345"
	secretCode := "func privateBankSecret() {}"

	rt.Logger().Info("policy-check",
		zap.String("api_key", secretKey),
		zap.String("prompt", secretCode),
		zap.Error(errors.New("untrusted err leaking "+secretKey)),
		zap.Any("raw_struct", struct{ Secret string }{Secret: secretKey}),
	)

	rt.RecordCompletion(ctx, domain.CompletionEvent{
		RequestID:        "req-42",
		Protocol:         domain.ProtocolMessages,
		PromptMode:       domain.PromptModeZeta1,
		Model:            "deepseek-v4.1-flash",
		PromptBytes:      400,
		OutputBytes:      96,
		PromptTokens:        110,
		CompletionTokens:    22,
		CacheReadTokens:     96,
		CacheCreationTokens: 14,
		Duration:            150 * time.Millisecond,
		Outcome:          "failure",
		ErrorCode:        domain.CodeUpstreamError,
		Cause:            errors.New("upstream echoed " + secretKey),
	})
	end()

	raw := buf.String()
	if strings.Contains(raw, secretKey) {
		t.Fatalf("secret API key leaked into ECS logs:\n%s", raw)
	}
	if strings.Contains(raw, secretCode) {
		t.Fatalf("source code prompt leaked into ECS logs:\n%s", raw)
	}

	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 ECS JSON lines, got %d:\n%s", len(lines), raw)
	}

	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("invalid ECS JSON line 1: %v", err)
	}
	if first["api_key"] != "[REDACTED]" || first["prompt"] != "[REDACTED]" || first["raw_struct"] != "[REDACTED_OBJECT]" {
		t.Fatalf("expected redacted fields in line 1, got %v", first)
	}

	var second map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatalf("invalid ECS JSON line 2: %v", err)
	}
	if second["trace.id"] != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("expected extracted W3C trace.id in ECS log, got %v (full=%v)", second["trace.id"], second)
	}
	if second["error.code"] != "upstream_error" || second["error.fingerprint"] == "" || second["error.fingerprint"] == nil {
		t.Fatalf("expected error.code and error.fingerprint, got code=%v fp=%v", second["error.code"], second["error.fingerprint"])
	}
	if second["custom.tokens.cache_read"] != float64(96) || second["custom.tokens.cache_creation"] != float64(14) {
		t.Fatalf("expected cache token metrics in ECS log, got cache_read=%v cache_creation=%v", second["custom.tokens.cache_read"], second["custom.tokens.cache_creation"])
	}
}

func TestLoopbackPprofRejectsNonLoopback(t *testing.T) {
	var buf bytes.Buffer
	rt := observability.New(observability.Config{Output: &buf})
	defer rt.Shutdown(context.Background())

	stop, ok := observability.StartLoopbackPprof(context.Background(), "0.0.0.0:6060", rt)
	if ok || stop != nil {
		t.Fatalf("expected non-loopback pprof bind to be rejected")
	}
}

func TestLoopbackPprofGuardsDebugAndSeconds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var buf bytes.Buffer
	rt := observability.New(observability.Config{Output: &buf, Level: "info"})
	defer rt.Shutdown(context.Background())

	stop, ok := observability.StartLoopbackPprof(ctx, "127.0.0.1:0", rt)
	if !ok || stop == nil {
		t.Fatalf("expected loopback pprof to start")
	}
	defer func() { _ = stop(context.Background()) }()

	// Extract actual listening addr from lifecycle log line.
	var rec map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(buf.String())), &rec); err != nil {
		t.Fatalf("parse lifecycle log: %v", err)
	}
	addr, _ := rec["custom.pprof.addr"].(string)
	if addr == "" {
		t.Fatalf("missing custom.pprof.addr in %v", rec)
	}

	resp, err := http.Get("http://" + addr + "/debug/pprof/goroutine?debug=2")
	if err != nil {
		t.Fatalf("get debug=2: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for debug=2, got %d", resp.StatusCode)
	}

	resp2, err := http.Get("http://" + addr + "/debug/pprof/profile?seconds=999")
	if err != nil {
		t.Fatalf("get seconds=999: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for seconds=999, got %d", resp2.StatusCode)
	}
}
