package upstream_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/upstream"
)

func TestUpstreamAllFourProtocols(t *testing.T) {
	t.Run("completions", func(t *testing.T) {
		var gotAuth string
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/completions" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"cmpl-1","model":"zeta","choices":[{"text":"return a + b","finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
		}))
		defer srv.Close()

		cli, err := upstream.NewClient(upstream.Config{
			Protocol:             domain.ProtocolCompletions,
			EndpointURL:          srv.URL,
			APIKey:               "test-key",
			AllowPrivateUpstream: true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		res, err := cli.Complete(context.Background(), domain.UpstreamRequest{
			Model:     "zeta",
			RawPrompt: "func add() {",
			MaxTokens: 64,
		})
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if gotAuth != "Bearer test-key" || gotBody["prompt"] != "func add() {" {
			t.Fatalf("unexpected outbound request auth=%q body=%v", gotAuth, gotBody)
		}
		if res.Text != "return a + b" || res.Usage.TotalTokens != 15 {
			t.Fatalf("unexpected response %+v", res)
		}
	})

	t.Run("messages", func(t *testing.T) {
		var gotKey, gotVer string
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/plan/v1/messages" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			gotKey = r.Header.Get("x-api-key")
			gotVer = r.Header.Get("anthropic-version")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"msg-1","model":"deepseek-v4.1-flash","stop_reason":"end_turn","content":[{"type":"thinking","text":"ignored"},{"type":"text","text":"<|editable_region_start|>\nreturn a+b\n<|editable_region_end|>"}],"usage":{"input_tokens":50,"output_tokens":12,"cache_read_input_tokens":1200,"cache_creation_input_tokens":40}}`))
		}))
		defer srv.Close()

		cli, err := upstream.NewClient(upstream.Config{
			Protocol:             domain.ProtocolMessages,
			EndpointURL:          srv.URL + "/api/plan",
			APIKey:               "ark-key",
			AllowPrivateUpstream: true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		res, err := cli.Complete(context.Background(), domain.UpstreamRequest{
			Model:           "deepseek-v4.1-flash",
			SystemPrompt:    "sys",
			UserPrompt:      "usr",
			MaxTokens:       128,
			DisableThinking: true,
			Stop:            []string{"<|editable_region_end|>", "   "},
		})
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if gotKey != "ark-key" || gotVer != "2023-06-01" {
			t.Fatalf("unexpected headers key=%q ver=%q", gotKey, gotVer)
		}
		thinking, _ := gotBody["thinking"].(map[string]any)
		if thinking == nil || thinking["type"] != "disabled" {
			t.Fatalf("expected thinking disabled payload, got %v", gotBody["thinking"])
		}
		if res.Text != "<|editable_region_start|>\nreturn a+b\n<|editable_region_end|>" ||
			res.Usage.PromptTokens != 1290 ||
			res.Usage.CacheReadTokens != 1200 ||
			res.Usage.CacheCreationTokens != 40 ||
			res.Usage.TotalTokens != 1302 {
			t.Fatalf("unexpected response %+v", res)
		}
	})

	t.Run("responses", func(t *testing.T) {
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/responses" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"resp-1","model":"gpt-4.1-mini","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"<|editable_region_start|>\nok()\n<|editable_region_end|>"}]}],"usage":{"input_tokens":30,"output_tokens":9,"total_tokens":39,"input_tokens_details":{"cached_tokens":24}}}`))
		}))
		defer srv.Close()

		cli, err := upstream.NewClient(upstream.Config{
			Protocol:             domain.ProtocolResponses,
			EndpointURL:          srv.URL + "/v1",
			APIKey:               "sk-openai",
			AllowPrivateUpstream: true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		res, err := cli.Complete(context.Background(), domain.UpstreamRequest{
			Model:           "gpt-4.1-mini",
			SystemPrompt:    "sys",
			UserPrompt:      "usr",
			MaxTokens:       128,
			ReasoningEffort: "minimal",
		})
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		reasoning, _ := gotBody["reasoning"].(map[string]any)
		if gotBody["store"] != false || reasoning == nil || reasoning["effort"] != "minimal" {
			t.Fatalf("unexpected responses body: %v", gotBody)
		}
		if res.Text != "<|editable_region_start|>\nok()\n<|editable_region_end|>" || res.Usage.TotalTokens != 39 || res.Usage.CacheReadTokens != 24 {
			t.Fatalf("unexpected responses result %+v", res)
		}
	})

	t.Run("chat_completions", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"chat-1","model":"qwen","choices":[{"finish_reason":"stop","message":{"content":"hello"}}],"usage":{"prompt_tokens":11,"completion_tokens":2,"total_tokens":13,"prompt_tokens_details":{"cached_tokens":8}}}`))
		}))
		defer srv.Close()

		cli, err := upstream.NewClient(upstream.Config{
			Protocol:             domain.ProtocolChatCompletions,
			EndpointURL:          srv.URL,
			APIKey:               "sk-chat",
			AllowPrivateUpstream: true,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		res, err := cli.Complete(context.Background(), domain.UpstreamRequest{
			Model:        "qwen",
			SystemPrompt: "sys",
			UserPrompt:   "usr",
			MaxTokens:    64,
		})
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if res.Text != "hello" || res.Usage.TotalTokens != 13 || res.Usage.CacheReadTokens != 8 {
			t.Fatalf("unexpected chat result %+v", res)
		}
	})
}

func TestSSRFBlocksLoopbackWhenPrivateUpstreamDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cli, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolCompletions,
		EndpointURL:          srv.URL,
		AllowPrivateUpstream: false,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = cli.Complete(context.Background(), domain.UpstreamRequest{
		Model:     "zeta",
		RawPrompt: "test",
	})
	var domErr *domain.Error
	if !errors.As(err, &domErr) || domErr.Code != domain.CodeUpstreamError {
		t.Fatalf("expected SSRF block domain.CodeUpstreamError, got %v", err)
	}
}

func TestRedirectsAreRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()

	cli, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolCompletions,
		EndpointURL:          srv.URL,
		AllowPrivateUpstream: true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = cli.Complete(context.Background(), domain.UpstreamRequest{
		Model:     "zeta",
		RawPrompt: "test",
	})
	var domErr *domain.Error
	if !errors.As(err, &domErr) || domErr.UpstreamStatus != http.StatusFound {
		t.Fatalf("expected non-followed 302 error, got %v", err)
	}
}

func TestHTTPClientPoolScaling(t *testing.T) {
	defCli := upstream.NewHTTPClient(true)
	defTr := defCli.Transport.(*http.Transport)
	if defTr.MaxIdleConnsPerHost != upstream.DefaultMaxIdleConnsPerHost || defTr.MaxIdleConns < 64 {
		t.Fatalf("unexpected default pool sizes: perHost=%d total=%d", defTr.MaxIdleConnsPerHost, defTr.MaxIdleConns)
	}

	scaledCli := upstream.NewHTTPClientWithPool(false, 96)
	scaledTr := scaledCli.Transport.(*http.Transport)
	if scaledTr.MaxIdleConnsPerHost != 96 || scaledTr.MaxIdleConns != 192 {
		t.Fatalf("unexpected scaled pool sizes: perHost=%d total=%d", scaledTr.MaxIdleConnsPerHost, scaledTr.MaxIdleConns)
	}
}

func TestResponsesHTTP200FailedStatusReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp-err","status":"failed","error":{"code":"server_error","message":"sensitive upstream detail"}}`))
	}))
	defer srv.Close()

	cli, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolResponses,
		EndpointURL:          srv.URL,
		AllowPrivateUpstream: true,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = cli.Complete(context.Background(), domain.UpstreamRequest{Model: "gpt-4.1-mini", UserPrompt: "hi"})
	var domErr *domain.Error
	if !errors.As(err, &domErr) || domErr.Code != domain.CodeUpstreamError {
		t.Fatalf("expected CodeUpstreamError on failed Responses status, got %v", err)
	}
}

func TestExtraHeadersCannotOverrideProtectedHeaders(t *testing.T) {
	var gotHost, gotCustom string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost = r.Host
		gotCustom = r.Header.Get("X-Custom-Tenant")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"c1","model":"m","choices":[{"text":"ok"}]}`))
	}))
	defer srv.Close()

	cli, err := upstream.NewClient(upstream.Config{
		Protocol:             domain.ProtocolCompletions,
		EndpointURL:          srv.URL,
		AllowPrivateUpstream: true,
		ExtraHeaders: map[string]string{
			"Host":            "evil.example.com",
			"Content-Length":  "999999",
			"X-Custom-Tenant": "team-a",
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := cli.Complete(context.Background(), domain.UpstreamRequest{Model: "m", RawPrompt: "x"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if gotHost == "evil.example.com" {
		t.Fatalf("protected Host header was overridden")
	}
	if gotCustom != "team-a" {
		t.Fatalf("expected safe extra header X-Custom-Tenant=team-a, got %q", gotCustom)
	}
}
