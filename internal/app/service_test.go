package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/app"
	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type stubUpstream struct {
	protocol domain.Protocol
	fn       func(ctx context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error)
}

func (s *stubUpstream) Protocol() domain.Protocol { return s.protocol }
func (s *stubUpstream) Complete(ctx context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
	return s.fn(ctx, req)
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type fixedID struct{ id string }

func (f fixedID) NewID() string { return f.id }

func TestCompletionServiceZeta1ToMessages(t *testing.T) {
	var gotReq domain.UpstreamRequest
	up := &stubUpstream{
		protocol: domain.ProtocolMessages,
		fn: func(_ context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
			gotReq = req
			return domain.UpstreamResponse{
				ID:           "msg_123",
				Model:        "deepseek-v4.1-flash",
				Text:         "```go\n<|editable_region_start|>\n    return a + b\n<|editable_region_end|>\n```",
				FinishReason: "end_turn",
				Usage:        domain.Usage{PromptTokens: 120, CompletionTokens: 18},
			}, nil
		},
	}

	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:    "deepseek-v4.1-flash",
		ForceModel:      true,
		DisableThinking: true,
		MaxConcurrency:  4,
	}, up, nil, fixedClock{now: time.Unix(1700000000, 0)}, fixedID{id: "req-1"})
	if err != nil {
		t.Fatalf("NewCompletionService: %v", err)
	}

	prompt := domain.FormatZeta1Prompt(
		"User edited calc.go:\n```diff\n+func add(a, b int) int\n```",
		"```calc.go\n<|editable_region_start|>\n    <|user_cursor_is_here|>\n<|editable_region_end|>\n```",
	)
	res, err := svc.Complete(context.Background(), domain.CompletionRequest{
		Model:  "zeta",
		Prompt: prompt,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	if gotReq.Model != "deepseek-v4.1-flash" {
		t.Fatalf("expected ForceModel override, got %q", gotReq.Model)
	}
	if !gotReq.DisableThinking {
		t.Fatalf("expected DisableThinking=true")
	}
	if gotReq.SystemPrompt == "" || gotReq.UserPrompt == "" {
		t.Fatalf("expected structured instruction prompt")
	}
	wantText := "<|editable_region_start|>\n    return a + b\n<|editable_region_end|>"
	if res.Text != wantText {
		t.Fatalf("res.Text = %q, want %q", res.Text, wantText)
	}
	if res.Usage.TotalTokens != 138 {
		t.Fatalf("expected TotalTokens=138, got %d", res.Usage.TotalTokens)
	}
}

func TestCompletionServiceCancellationPropagates(t *testing.T) {
	started := make(chan struct{})
	up := &stubUpstream{
		protocol: domain.ProtocolResponses,
		fn: func(ctx context.Context, _ domain.UpstreamRequest) (domain.UpstreamResponse, error) {
			close(started)
			<-ctx.Done()
			return domain.UpstreamResponse{}, ctx.Err()
		},
	}

	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:   "gpt-4.1-mini",
		MaxConcurrency: 2,
	}, up, nil, nil, nil)
	if err != nil {
		t.Fatalf("NewCompletionService: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := svc.Complete(ctx, domain.CompletionRequest{Prompt: "func main() {"})
		errCh <- err
	}()

	<-started
	cancel()

	gotErr := <-errCh
	var domErr *domain.Error
	if !errors.As(gotErr, &domErr) || domErr.Code != domain.CodeCanceled {
		t.Fatalf("expected CodeCanceled, got %v", gotErr)
	}
}

func TestCompletionServiceTimeoutClassification(t *testing.T) {
	up := &stubUpstream{
		protocol: domain.ProtocolCompletions,
		fn: func(ctx context.Context, _ domain.UpstreamRequest) (domain.UpstreamResponse, error) {
			<-ctx.Done()
			return domain.UpstreamResponse{}, ctx.Err()
		},
	}

	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:    "zeta",
		UpstreamTimeout: 25 * time.Millisecond,
	}, up, nil, nil, nil)
	if err != nil {
		t.Fatalf("NewCompletionService: %v", err)
	}

	_, gotErr := svc.Complete(context.Background(), domain.CompletionRequest{Prompt: "hello"})
	var domErr *domain.Error
	if !errors.As(gotErr, &domErr) || domErr.Code != domain.CodeUpstreamTimeout {
		t.Fatalf("expected CodeUpstreamTimeout, got %v", gotErr)
	}
}

func TestCompletionServiceQueueWaitHonorsTimeout(t *testing.T) {
	started := make(chan struct{})
	releaseFirst := make(chan struct{})
	up := &stubUpstream{
		protocol: domain.ProtocolMessages,
		fn: func(ctx context.Context, _ domain.UpstreamRequest) (domain.UpstreamResponse, error) {
			select {
			case <-started:
			default:
				close(started)
			}
			select {
			case <-releaseFirst:
				return domain.UpstreamResponse{Text: "ok"}, nil
			case <-ctx.Done():
				return domain.UpstreamResponse{}, ctx.Err()
			}
		},
	}

	svc, err := app.NewCompletionService(app.ServiceConfig{
		DefaultModel:    "deepseek-v4.1-flash",
		UpstreamTimeout: 80 * time.Millisecond,
		MaxConcurrency:  1,
	}, up, nil, nil, nil)
	if err != nil {
		t.Fatalf("NewCompletionService: %v", err)
	}

	// Occupy the single concurrency slot.
	doneFirst := make(chan struct{})
	go func() {
		defer close(doneFirst)
		_, _ = svc.Complete(context.Background(), domain.CompletionRequest{Prompt: "first"})
	}()
	<-started

	// Second request waits in queue and must fail with CodeUpstreamTimeout (~80ms),
	// not wait indefinitely behind the first request.
	t0 := time.Now()
	_, gotErr := svc.Complete(context.Background(), domain.CompletionRequest{Prompt: "second"})
	elapsed := time.Since(t0)
	close(releaseFirst)
	<-doneFirst

	var domErr *domain.Error
	if !errors.As(gotErr, &domErr) || domErr.Code != domain.CodeUpstreamTimeout {
		t.Fatalf("expected queued request to fail with CodeUpstreamTimeout, got %v", gotErr)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("queued request waited too long: %v", elapsed)
	}
}

func TestCompletionServiceZeta1QualityControls(t *testing.T) {
	t.Run("defaults temperature=0, auto-injects stop, and raises dynamic max_tokens", func(t *testing.T) {
		var gotReq domain.UpstreamRequest
		up := &stubUpstream{
			protocol: domain.ProtocolMessages,
			fn: func(_ context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
				gotReq = req
				return domain.UpstreamResponse{
					Text:         "<|editable_region_start|>\nok\n<|editable_region_end|>",
					FinishReason: "stop",
				}, nil
			},
		}

		svc, err := app.NewCompletionService(app.ServiceConfig{
			DefaultModel:     "fast-model",
			DefaultMaxTokens: 256,
			MaxAllowedTokens: 2048,
		}, up, nil, nil, nil)
		if err != nil {
			t.Fatalf("NewCompletionService: %v", err)
		}

		largeBody := strings.Repeat("\tline := computeValue(x)\n", 60) // ~1440 bytes -> floor ~640
		prompt := domain.FormatZeta1Prompt(
			"",
			"```big.go\n<|editable_region_start|>\n"+largeBody+"\treturn <|user_cursor_is_here|>\n<|editable_region_end|>\n```",
		)
		_, err = svc.Complete(context.Background(), domain.CompletionRequest{
			Prompt:    prompt,
			MaxTokens: 128,
		})
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if gotReq.Temperature == nil || *gotReq.Temperature != 0.0 {
			t.Fatalf("expected default Zeta1 temperature 0.0, got %v", gotReq.Temperature)
		}
		if gotReq.MaxTokens < 600 || gotReq.MaxTokens > 2048 {
			t.Fatalf("expected dynamic max_tokens floor raised above 600, got %d", gotReq.MaxTokens)
		}
		if len(gotReq.Stop) != 1 || gotReq.Stop[0] != domain.EditableRegionEndMarker {
			t.Fatalf("expected auto-injected end marker stop sequence, got %v", gotReq.Stop)
		}
	})

	t.Run("clamps dynamic max_tokens to MaxAllowedTokens", func(t *testing.T) {
		var gotReq domain.UpstreamRequest
		up := &stubUpstream{
			protocol: domain.ProtocolMessages,
			fn: func(_ context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
				gotReq = req
				return domain.UpstreamResponse{
					Text:         "<|editable_region_start|>\nok\n<|editable_region_end|>",
					FinishReason: "stop",
				}, nil
			},
		}
		svc, _ := app.NewCompletionService(app.ServiceConfig{
			DefaultModel:     "fast-model",
			DefaultMaxTokens: 256,
			MaxAllowedTokens: 320,
		}, up, nil, nil, nil)

		largeBody := strings.Repeat("\tline := computeValue(x)\n", 60)
		prompt := domain.FormatZeta1Prompt("", "```big.go\n<|editable_region_start|>\n"+largeBody+"<|editable_region_end|>\n```")
		if _, err := svc.Complete(context.Background(), domain.CompletionRequest{Prompt: prompt, MaxTokens: 128}); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if gotReq.MaxTokens != 320 {
			t.Fatalf("expected max_tokens clamped to 320, got %d", gotReq.MaxTokens)
		}
	})

	t.Run("omits auto temperature=0 when ReasoningEffort is non-empty and honors explicit temp", func(t *testing.T) {
		var gotReq domain.UpstreamRequest
		up := &stubUpstream{
			protocol: domain.ProtocolResponses,
			fn: func(_ context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
				gotReq = req
				return domain.UpstreamResponse{
					Text:         "<|editable_region_start|>\nok\n<|editable_region_end|>",
					FinishReason: "stop",
				}, nil
			},
		}
		svc, _ := app.NewCompletionService(app.ServiceConfig{
			DefaultModel:    "reason-model",
			ReasoningEffort: "minimal",
		}, up, nil, nil, nil)

		prompt := domain.FormatZeta1Prompt("", "```a.go\n<|editable_region_start|>\nreturn <|user_cursor_is_here|>\n<|editable_region_end|>\n```")
		if _, err := svc.Complete(context.Background(), domain.CompletionRequest{Prompt: prompt}); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if gotReq.Temperature != nil {
			t.Fatalf("expected nil temperature when ReasoningEffort is minimal, got %v", *gotReq.Temperature)
		}

		explicit := 0.3
		if _, err := svc.Complete(context.Background(), domain.CompletionRequest{Prompt: prompt, Temperature: &explicit}); err != nil {
			t.Fatalf("Complete explicit temp: %v", err)
		}
		if gotReq.Temperature == nil || *gotReq.Temperature != 0.3 {
			t.Fatalf("expected explicit temperature 0.3, got %v", gotReq.Temperature)
		}
	})

	t.Run("length truncation without end marker falls back to untouched EditableRegion", func(t *testing.T) {
		up := &stubUpstream{
			protocol: domain.ProtocolMessages,
			fn: func(_ context.Context, _ domain.UpstreamRequest) (domain.UpstreamResponse, error) {
				return domain.UpstreamResponse{
					Text:         "<|editable_region_start|>\nfunc work() {\n\tstep1()",
					FinishReason: "length",
				}, nil
			},
		}
		svc, _ := app.NewCompletionService(app.ServiceConfig{DefaultModel: "m"}, up, nil, nil, nil)

		prompt := domain.FormatZeta1Prompt(
			"",
			"```work.go\n<|editable_region_start|>\nfunc work() {\n\tstep1()\n\tstep2(<|user_cursor_is_here|>)\n}\n<|editable_region_end|>\n```",
		)
		res, err := svc.Complete(context.Background(), domain.CompletionRequest{Prompt: prompt})
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		want := "<|editable_region_start|>\nfunc work() {\n\tstep1()\n\tstep2()\n}\n<|editable_region_end|>"
		if res.Text != want {
			t.Fatalf("expected safe fallback to original region:\ngot:  %q\nwant: %q", res.Text, want)
		}
	})
}
