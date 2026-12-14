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

	"go.uber.org/zap"

	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/observability"
)

func TestECSZapLoggingAndStrictRedaction(t *testing.T) {
	var buf bytes.Buffer
	rt := observability.New(observability.Config{
		Service: "llm2zeta",
		Version: "0.1.0",
		SHA:     "abcdef123456",
		Level:   "debug",
		Output:  &buf,
	})
	defer rt.Shutdown(context.Background())

	hdr := http.Header{}
	hdr.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00")
	ctx, end := rt.StartServerSpan(context.Background(), "POST /v1/completions", hdr)

	secretKey := "sk-super-secret-value-12345"
	secretCode := "func privateBankSecret() {}"

	rt.Logger().Info("policy-check",
		zap.String("api_key", secretKey),
		zap.String("prompt", secretCode),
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
