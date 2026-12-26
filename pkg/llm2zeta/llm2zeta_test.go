package llm2zeta_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zzqDeco/llm2zeta/pkg/llm2zeta"
)

func TestPublicPackageNewHandler(t *testing.T) {
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp_1","model":"gpt-4.1-mini","status":"completed","output_text":"<|editable_region_start|>\n\treturn a + b\n<|editable_region_end|>","usage":{"input_tokens":42,"output_tokens":9,"total_tokens":51}}`))
	}))
	defer upstreamSrv.Close()

	h, err := llm2zeta.NewHandler(llm2zeta.Config{
		Protocol:             llm2zeta.ProtocolResponses,
		UpstreamURL:          upstreamSrv.URL,
		Model:                "gpt-4.1-mini",
		ForceModel:           true,
		APIKey:               "sk-test",
		InboundAPIKey:        "local-secret",
		AllowPrivateUpstream: true,
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	prompt := llm2zeta.FormatZeta1Prompt(
		"User edited add.go:\n```diff\n+func Add(a, b int) int\n```",
		"```add.go\n<|editable_region_start|>\n\treturn <|user_cursor_is_here|>\n<|editable_region_end|>\n```",
	)
	body, _ := json.Marshal(map[string]any{
		"model":      "zeta",
		"prompt":     prompt,
		"max_tokens": 128,
		"stop":       []string{llm2zeta.EditableRegionEndMarker},
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer local-secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := "<|editable_region_start|>\n\treturn a + b\n<|editable_region_end|>"
	if len(resp.Choices) != 1 || resp.Choices[0].Text != want {
		t.Fatalf("got choices=%+v, want %q", resp.Choices, want)
	}
}

func TestManagedHandlerShutdown(t *testing.T) {
	mh, err := llm2zeta.NewManagedHandler(llm2zeta.Config{
		Protocol:             llm2zeta.ProtocolCompletions,
		UpstreamURL:          "http://127.0.0.1:11434/v1/completions",
		Model:                "zeta",
		AllowPrivateUpstream: true,
		EnableECSLogging:     true,
		LogLevel:             "error",
	})
	if err != nil {
		t.Fatalf("NewManagedHandler: %v", err)
	}
	if err := mh.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestPublicZeta1ParseAndSanitize(t *testing.T) {
	prompt := llm2zeta.FormatZeta1Prompt(
		"",
		"```calc.go\npackage calc\n<|editable_region_start|>\nfunc Add(a, b int) int {\n\treturn <|user_cursor_is_here|>\n}\n<|editable_region_end|>\nfunc Sub(a, b int) int { return a - b }\n```",
	)
	parts, ok := llm2zeta.ParseZeta1Prompt(prompt)
	if !ok {
		t.Fatal("ParseZeta1Prompt failed")
	}
	if parts.ExcerptPrefix != "package calc" || parts.ExcerptSuffix != "func Sub(a, b int) int { return a - b }" {
		t.Fatalf("unexpected prefix/suffix: %+v", parts)
	}

	raw := "<|editable_region_start|>\npackage calc\nfunc Add(a, b int) int {\n\treturn a + b\n}\nfunc Sub(a, b int) int { return a - b }\n<|editable_region_end|>"
	got := llm2zeta.SanitizeZeta1Output(raw, parts, "stop", true)
	want := "<|editable_region_start|>\nfunc Add(a, b int) int {\n\treturn a + b\n}\n<|editable_region_end|>"
	if got != want {
		t.Fatalf("SanitizeZeta1Output mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}
