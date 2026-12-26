package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

const (
	DefaultMaxTokens       = 512
	DefaultMaxAllowedToken = 4096
	DefaultUpstreamTimeout = 15 * time.Second
	DefaultMaxConcurrency  = 8
)

// ServiceConfig controls CompletionService orchestration behavior.
type ServiceConfig struct {
	DefaultModel       string
	ForceModel         bool
	DefaultMaxTokens   int
	MaxAllowedTokens   int
	DefaultTemperature *float64
	DisableThinking    bool
	ReasoningEffort    string
	SystemPrompt       string
	UpstreamTimeout    time.Duration
	MaxConcurrency     int
}

// CompletionService orchestrates inbound completion translation, concurrency
// limiting, upstream execution, output sanitization, and boundary telemetry.
type CompletionService struct {
	cfg      ServiceConfig
	upstream domain.UpstreamClient
	observer domain.Observer
	clock    domain.Clock
	ids      domain.IDGenerator
	limiter  *Limiter
}

// NewCompletionService constructs a CompletionService with safe defaults.
func NewCompletionService(
	cfg ServiceConfig,
	upstream domain.UpstreamClient,
	observer domain.Observer,
	clock domain.Clock,
	ids domain.IDGenerator,
) (*CompletionService, error) {
	if upstream == nil {
		return nil, domain.NewConfigInvalidError("upstream client is required", nil)
	}
	if cfg.DefaultMaxTokens <= 0 {
		cfg.DefaultMaxTokens = DefaultMaxTokens
	}
	if cfg.MaxAllowedTokens <= 0 {
		cfg.MaxAllowedTokens = DefaultMaxAllowedToken
	}
	if cfg.DefaultMaxTokens > cfg.MaxAllowedTokens {
		cfg.DefaultMaxTokens = cfg.MaxAllowedTokens
	}
	if cfg.UpstreamTimeout <= 0 {
		cfg.UpstreamTimeout = DefaultUpstreamTimeout
	}
	if cfg.MaxConcurrency < 0 {
		cfg.MaxConcurrency = DefaultMaxConcurrency
	}
	if observer == nil {
		observer = domain.NoopObserver{}
	}
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if ids == nil {
		ids = randomIDGenerator{}
	}

	return &CompletionService{
		cfg:      cfg,
		upstream: upstream,
		observer: observer,
		clock:    clock,
		ids:      ids,
		limiter:  NewLimiter(cfg.MaxConcurrency),
	}, nil
}

// Complete processes a Zed /v1/completions request against the configured upstream.
func (s *CompletionService) Complete(ctx context.Context, req domain.CompletionRequest) (domain.CompletionResult, error) {
	start := s.clock.Now()
	reqID := strings.TrimSpace(req.RequestID)
	if reqID == "" {
		reqID = s.ids.NewID()
	}

	protocol := s.upstream.Protocol()
	model := s.resolveModel(req.Model)
	promptBytes := len(req.Prompt)

	if strings.TrimSpace(req.Prompt) == "" {
		err := domain.NewInvalidRequestError("prompt must not be empty", nil)
		s.recordFailure(ctx, reqID, protocol, domain.PromptModeRaw, model, promptBytes, start, err)
		return domain.CompletionResult{}, err
	}
	if model == "" {
		err := domain.NewInvalidRequestError("model is required (neither configured nor supplied in request)", nil)
		s.recordFailure(ctx, reqID, protocol, domain.PromptModeRaw, model, promptBytes, start, err)
		return domain.CompletionResult{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, s.cfg.UpstreamTimeout)
	defer cancel()

	release, err := s.limiter.Acquire(callCtx)
	if err != nil {
		domErr := classifyCallError(ctx, callCtx, err)
		s.recordFailure(ctx, reqID, protocol, domain.PromptModeRaw, model, promptBytes, start, domErr)
		return domain.CompletionResult{}, domErr
	}
	defer release()

	var (
		mode                  domain.PromptMode
		parts                 domain.Zeta1Parts
		sysPrompt, userPrompt string
	)
	if protocol.UsesInstructionPrompt() {
		sysPrompt, userPrompt, mode, parts = domain.BuildInstructionPrompt(req.Prompt, s.cfg.SystemPrompt)
	} else {
		if parsed, ok := domain.ParseZeta1Prompt(req.Prompt); ok {
			mode = domain.PromptModeZeta1
			parts = parsed
		} else {
			mode = domain.PromptModeRaw
		}
	}

	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = s.cfg.DefaultMaxTokens
	}
	if mode == domain.PromptModeZeta1 && (protocol.UsesInstructionPrompt() || parts.ResponsePrefill == "") {
		if floor := domain.RecommendedZeta1MaxTokens(parts.EditableRegion); floor > maxTokens {
			maxTokens = floor
		}
	}
	if maxTokens > s.cfg.MaxAllowedTokens {
		maxTokens = s.cfg.MaxAllowedTokens
	}

	temp := req.Temperature
	if temp == nil && s.cfg.DefaultTemperature != nil {
		v := *s.cfg.DefaultTemperature
		temp = &v
	}
	if temp == nil && mode == domain.PromptModeZeta1 {
		eff := strings.TrimSpace(s.cfg.ReasoningEffort)
		if eff == "" || strings.EqualFold(eff, "none") {
			zero := 0.0
			temp = &zero
		}
	}

	stops := append([]string(nil), req.Stop...)
	if mode == domain.PromptModeZeta1 {
		stops = domain.EnsureZeta1StopSequences(stops)
	}

	upReq := domain.UpstreamRequest{
		RequestID:       reqID,
		Model:           model,
		MaxTokens:       maxTokens,
		Temperature:     temp,
		Stop:            stops,
		DisableThinking: s.cfg.DisableThinking,
		ReasoningEffort: s.cfg.ReasoningEffort,
		PromptMode:      mode,
	}
	if protocol.UsesInstructionPrompt() {
		upReq.SystemPrompt = sysPrompt
		upReq.UserPrompt = userPrompt
	} else {
		upReq.RawPrompt = req.Prompt
	}

	upResp, callErr := s.upstream.Complete(callCtx, upReq)
	if callErr != nil {
		domErr := classifyCallError(ctx, callCtx, callErr)
		s.recordFailure(ctx, reqID, protocol, mode, model, promptBytes, start, domErr)
		return domain.CompletionResult{}, domErr
	}

	outputText := upResp.Text
	if protocol.UsesInstructionPrompt() {
		if mode == domain.PromptModeZeta1 {
			outputText = domain.SanitizeZeta1Output(upResp.Text, parts, upResp.FinishReason, true)
		} else {
			outputText = domain.CleanCompletionOutput(upResp.Text, mode, false)
		}
	}

	respID := strings.TrimSpace(upResp.ID)
	if respID == "" {
		respID = "cmpl-" + reqID
	}
	respModel := strings.TrimSpace(upResp.Model)
	if respModel == "" {
		respModel = model
	}
	finishReason := strings.TrimSpace(upResp.FinishReason)
	if finishReason == "" {
		finishReason = "stop"
	}

	usage := upResp.Usage
	if usage.TotalTokens == 0 && (usage.PromptTokens > 0 || usage.CompletionTokens > 0) {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}

	result := domain.CompletionResult{
		ID:           respID,
		Model:        respModel,
		Text:         outputText,
		FinishReason: finishReason,
		Usage:        usage,
		PromptMode:   mode,
		Created:      s.clock.Now().Unix(),
	}

	s.observer.RecordCompletion(ctx, domain.CompletionEvent{
		RequestID:           reqID,
		Protocol:            protocol,
		PromptMode:          mode,
		Model:               respModel,
		PromptBytes:         promptBytes,
		OutputBytes:         len(outputText),
		PromptTokens:        usage.PromptTokens,
		CompletionTokens:    usage.CompletionTokens,
		CacheReadTokens:     usage.CacheReadTokens,
		CacheCreationTokens: usage.CacheCreationTokens,
		Duration:            s.clock.Now().Sub(start),
		Outcome:             "success",
	})
	return result, nil
}

func (s *CompletionService) resolveModel(reqModel string) string {
	reqModel = strings.TrimSpace(reqModel)
	defModel := strings.TrimSpace(s.cfg.DefaultModel)
	if s.cfg.ForceModel && defModel != "" {
		return defModel
	}
	if reqModel != "" {
		return reqModel
	}
	return defModel
}

func (s *CompletionService) recordFailure(
	ctx context.Context,
	reqID string,
	protocol domain.Protocol,
	mode domain.PromptMode,
	model string,
	promptBytes int,
	start time.Time,
	err *domain.Error,
) {
	s.observer.RecordCompletion(ctx, domain.CompletionEvent{
		RequestID:      reqID,
		Protocol:       protocol,
		PromptMode:     mode,
		Model:          model,
		PromptBytes:    promptBytes,
		Duration:       s.clock.Now().Sub(start),
		Outcome:        "failure",
		ErrorCode:      err.Code,
		UpstreamStatus: err.UpstreamStatus,
		Cause:          err.Cause,
	})
}

func classifyCallError(parentCtx, callCtx context.Context, err error) *domain.Error {
	if parentCtx.Err() != nil {
		return domain.NewCanceledError(parentCtx.Err())
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return domain.NewUpstreamTimeoutError(err)
	}
	if errors.Is(err, context.Canceled) {
		return domain.NewCanceledError(err)
	}
	var domErr *domain.Error
	if errors.As(err, &domErr) {
		return domErr
	}
	return domain.NewUpstreamError("upstream request failed", 0, err)
}

type randomIDGenerator struct{}

func (randomIDGenerator) NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-fallback"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}
