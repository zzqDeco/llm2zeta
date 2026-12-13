package internal_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpadapter "github.com/zzqDeco/llm2zeta/internal/adapter/http"
	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/observability"
	"github.com/zzqDeco/llm2zeta/internal/infra/upstream"
)

func TestEndToEndAuthGzipDrainAndLogRedaction(t *testing.T) {
	secretKey := "ark-secret-key-999999"
	secretPromptCode := "const ultraSecretCustomerToken = 42"

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/plan/v1/messages" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != secretKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg-99","model":"deepseek-v4.1-flash","stop_reason":"end_turn","content":[{"type":"text","text":"<|editable_region_start|>\nconst ultraSecretCustomerToken = 42\nreturn ultraSecretCustomerToken\n<|editable_region_end|>"}],"usage":{"input_tokens":80,"output_tokens":14}}`))
	}))
	defer upstreamSrv.Close()

	var logBuf bytes.Buffer
	obs := observability.New(observability.Config{
		Service: "llm2zeta",
		Version: "0.1.0",
		SHA:     "deadbeef1234",
		Level:   "debug",
		Output:  &logBuf,
	})
	defer obs.Shutdown(context.Background())

	upClient, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolMessages,
		EndpointURL:          upstreamSrv.URL + "/api/plan",
		APIKey:               secretKey,
		AllowPrivateUpstream: true,
		Observer:             obs,
		Propagator:           obs,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:    "deepseek-v4.1-flash",
		ForceModel:      true,
		DisableThinking: true,
		UpstreamTimeout: 5 * time.Second,
		MaxConcurrency:  4,
	}, upClient, obs, domain.SystemClock{}, nil)
	if err != nil {
		t.Fatalf("NewCompletionService: %v", err)
	}

	handler := httpadapter.NewHandler(httpadapter.Config{
		InboundAPIKey: "inbound-token-xyz",
		MaxBodyBytes:  1024 * 1024,
		Version:       "0.1.0",
		SHA:           "deadbeef1234",
		Protocol:      domain.ProtocolMessages,
		Model:         "deepseek-v4.1-flash",
	}, svc, obs, obs)

	// 1. Unauthenticated /v1/completions must be rejected with 401.
	unauthReq := httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(`{"prompt":"hi"}`))
	unauthRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthRec.Code)
	}

	// 2. Gzip-compressed authorized Zeta1 completion succeeds.
	zetaPrompt := domain.FormatZeta1Prompt(
		"User edited main.ts",
		"```main.ts\n<|editable_region_start|>\n"+secretPromptCode+"\n<|user_cursor_is_here|>\n<|editable_region_end|>\n```",
	)
	rawBody, _ := json.Marshal(map[string]any{
		"model":      "zeta",
		"prompt":     zetaPrompt,
		"max_tokens": 128,
		"stop":       "<|editable_region_end|>",
	})
	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	_, _ = gzw.Write(rawBody)
	_ = gzw.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/completions", &gzBuf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Authorization", "Bearer inbound-token-xyz")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Health & readiness drain semantics.
	readyRec := httptest.NewRecorder()
	handler.ServeHTTP(readyRec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if readyRec.Code != http.StatusOK {
		t.Fatalf("expected /readyz 200, got %d", readyRec.Code)
	}
	handler.SetDraining(true)
	drainRec := httptest.NewRecorder()
	handler.ServeHTTP(drainRec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if drainRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected /readyz 503 when draining, got %d", drainRec.Code)
	}

	// 4. Verify strict ECS log redaction: zero secrets or user code leaked.
	logs := logBuf.String()
	for _, sensitive := range []string{secretKey, "inbound-token-xyz", secretPromptCode, upstreamSrv.URL} {
		if strings.Contains(logs, sensitive) {
			t.Fatalf("sensitive material %q leaked into ECS logs:\n%s", sensitive, logs)
		}
	}
}
