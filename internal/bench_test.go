package internal_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpadapter "github.com/zzqDeco/llm2zeta/internal/adapter/http"
	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/upstream"
)

func BenchmarkEndToEndCompletionsMessages(b *testing.B) {
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg-b","model":"bench","stop_reason":"end_turn","content":[{"type":"text","text":"<|editable_region_start|>\n\treturn a + b\n<|editable_region_end|>"}],"usage":{"input_tokens":500,"output_tokens":32,"cache_read_input_tokens":700}}`))
	}))
	defer upSrv.Close()

	upClient, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolMessages,
		EndpointURL:          upSrv.URL + "/api/plan",
		APIKey:               "bench-key",
		AllowPrivateUpstream: true,
		MaxIdleConnsPerHost:  64,
	})
	if err != nil {
		b.Fatalf("NewClient: %v", err)
	}
	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:    "bench",
		ForceModel:      true,
		DisableThinking: true,
		UpstreamTimeout: 5 * time.Second,
		MaxConcurrency:  64,
	}, upClient, domain.NoopObserver{}, domain.SystemClock{}, nil)
	if err != nil {
		b.Fatalf("NewCompletionService: %v", err)
	}
	handler := httpadapter.NewHandler(httpadapter.Config{
		MaxBodyBytes: 2 * 1024 * 1024,
		Protocol:     domain.ProtocolMessages,
		Model:        "bench",
	}, svc, domain.NoopObserver{}, domain.NoopTracePropagator{})

	prompt := domain.FormatZeta1Prompt(
		"User edited main.go",
		"```main.go\n"+strings.Repeat("\tx := 1\n", 80)+"<|editable_region_start|>\n\treturn <|user_cursor_is_here|>\n<|editable_region_end|>\n```",
	)
	reqBody, _ := json.Marshal(map[string]any{
		"model":      "zeta",
		"prompt":     prompt,
		"max_tokens": 128,
		"stop":       []string{domain.EditableRegionEndMarker},
	})

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodPost, "/v1/completions", bytes.NewReader(reqBody))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("unexpected status %d", rec.Code)
			}
		}
	})
}
