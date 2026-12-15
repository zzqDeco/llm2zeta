package internal_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/adapter/cli"
	httpadapter "github.com/zzqDeco/llm2zeta/internal/adapter/http"
	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/config"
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

func TestEndToEndQueueTimeoutBounded(t *testing.T) {
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timer := time.NewTimer(250 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"msg-q","model":"m","stop_reason":"end_turn","content":[{"type":"text","text":"<|editable_region_start|>\nok\n<|editable_region_end|>"}],"usage":{"input_tokens":10,"output_tokens":4}}`))
		case <-r.Context().Done():
			return
		}
	}))
	defer upSrv.Close()

	upClient, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolMessages,
		EndpointURL:          upSrv.URL,
		AllowPrivateUpstream: true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:    "m",
		ForceModel:      true,
		UpstreamTimeout: 120 * time.Millisecond,
		MaxConcurrency:  1,
	}, upClient, nil, nil, nil)
	if err != nil {
		t.Fatalf("NewCompletionService: %v", err)
	}
	handler := httpadapter.NewHandler(httpadapter.Config{
		Protocol: domain.ProtocolMessages,
		Model:    "m",
	}, svc, nil, nil)

	srv := httptest.NewServer(handler)
	defer srv.Close()

	const workers = 5
	statuses := make(chan int, workers)
	start := time.Now()
	for i := 0; i < workers; i++ {
		go func() {
			resp, err := http.Post(srv.URL+"/v1/completions", "application/json", strings.NewReader(`{"prompt":"hi"}`))
			if err != nil {
				statuses <- 0
				return
			}
			_ = resp.Body.Close()
			statuses <- resp.StatusCode
		}()
	}

	var got504 int
	for i := 0; i < workers; i++ {
		if <-statuses == http.StatusGatewayTimeout {
			got504++
		}
	}
	elapsed := time.Since(start)
	if got504 != workers {
		t.Fatalf("expected all %d requests to time out with 504 within bounded timeout, got %d", workers, got504)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("queued requests exceeded bounded timeout: elapsed=%v", elapsed)
	}
}

func TestStreamTrueRejectedAndRequestIDSanitized(t *testing.T) {
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c1","model":"m","choices":[{"text":"ok"}]}`))
	}))
	defer upSrv.Close()

	upClient, _ := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolCompletions,
		EndpointURL:          upSrv.URL,
		AllowPrivateUpstream: true,
	})
	svc, _ := app.NewCompletionService(app.ServiceConfig{DefaultModel: "m"}, upClient, nil, nil, nil)
	handler := httpadapter.NewHandler(httpadapter.Config{Protocol: domain.ProtocolCompletions, Model: "m"}, svc, nil, nil)

	// 1. stream: true must be rejected with 400.
	streamReq := httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(`{"prompt":"hi","stream":true}`))
	streamRec := httptest.NewRecorder()
	handler.ServeHTTP(streamRec, streamReq)
	if streamRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for stream=true, got %d body=%s", streamRec.Code, streamRec.Body.String())
	}

	// 2. Unsafe X-Request-Id with whitespace/punctuation is replaced; safe ID is preserved.
	unsafeReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	unsafeReq.Header.Set("X-Request-Id", "bad id;drop table")
	unsafeRec := httptest.NewRecorder()
	handler.ServeHTTP(unsafeRec, unsafeReq)
	if got := unsafeRec.Header().Get("X-Request-Id"); got == "bad id;drop table" || got == "" {
		t.Fatalf("expected unsafe X-Request-Id to be replaced, got %q", got)
	}

	safeReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	safeReq.Header.Set("X-Request-Id", "zed_req-123.abc")
	safeRec := httptest.NewRecorder()
	handler.ServeHTTP(safeRec, safeReq)
	if got := safeRec.Header().Get("X-Request-Id"); got != "zed_req-123.abc" {
		t.Fatalf("expected safe X-Request-Id to be preserved, got %q", got)
	}
}

func TestInitTemplatesLoadCleanly(t *testing.T) {
	protocols := []domain.Protocol{
		domain.ProtocolCompletions,
		domain.ProtocolMessages,
		domain.ProtocolResponses,
		domain.ProtocolChatCompletions,
	}
	dir := t.TempDir()
	for _, proto := range protocols {
		t.Run(string(proto), func(t *testing.T) {
			cfgPath := filepath.Join(dir, string(proto)+".yaml")
			var out, errBuf bytes.Buffer
			code := cli.Execute([]string{"init", "--protocol", string(proto), "--output", cfgPath}, &out, &errBuf, cli.Hooks{})
			if code != 0 {
				t.Fatalf("init %s failed (code=%d): %s", proto, code, errBuf.String())
			}
			cfg, err := config.Load(config.Overrides{ConfigFile: cfgPath}, func(k string) (string, bool) {
				if k == "LLM2ZETA_API_KEY" {
					return "test-key", true
				}
				return "", false
			})
			if err != nil {
				t.Fatalf("config.Load failed for %s init template: %v", proto, err)
			}
			if cfg.Protocol != proto {
				t.Fatalf("expected protocol %s, got %s", proto, cfg.Protocol)
			}
		})
	}
}
