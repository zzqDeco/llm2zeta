package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type responsesClient struct {
	base *baseTransport
}

func (c *responsesClient) Protocol() domain.Protocol {
	return domain.ProtocolResponses
}

type responsesReasoning struct {
	Effort string `json:"effort"`
}

type responsesPayload struct {
	Model           string              `json:"model"`
	Instructions    string              `json:"instructions,omitempty"`
	Input           string              `json:"input"`
	MaxOutputTokens int                 `json:"max_output_tokens,omitempty"`
	Temperature     *float64            `json:"temperature,omitempty"`
	Reasoning       *responsesReasoning `json:"reasoning,omitempty"`
	Store           bool                `json:"store"`
	Stream          bool                `json:"stream"`
}

type responsesResponse struct {
	ID         string `json:"id"`
	Model      string `json:"model"`
	Status     string `json:"status"`
	OutputText string `json:"output_text"`
	Error      *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage struct {
		InputTokens        int `json:"input_tokens"`
		OutputTokens       int `json:"output_tokens"`
		TotalTokens        int `json:"total_tokens"`
		InputTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
}

func (c *responsesClient) Complete(ctx context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
	payload := responsesPayload{
		Model:           req.Model,
		Instructions:    req.SystemPrompt,
		Input:           req.UserPrompt,
		MaxOutputTokens: req.MaxTokens,
		Temperature:     req.Temperature,
		Store:           false,
		Stream:          false,
	}
	if eff := strings.TrimSpace(req.ReasoningEffort); eff != "" {
		payload.Reasoning = &responsesReasoning{Effort: eff}
	}

	raw, err := c.base.doJSON(ctx, req.RequestID, req.Model, payload, nil)
	if err != nil {
		return domain.UpstreamResponse{}, err
	}

	var parsed responsesResponse
	if err := json.Unmarshal(raw.body, &parsed); err != nil {
		return domain.UpstreamResponse{}, c.base.recordDecodeFailure(ctx, req.RequestID, req.Model, raw, err)
	}

	if parsed.Error != nil || parsed.Status == "failed" || parsed.Status == "cancelled" {
		cause := fmt.Errorf("responses status=%q", parsed.Status)
		if parsed.Error != nil {
			cause = fmt.Errorf("responses error code=%q message=%q", parsed.Error.Code, parsed.Error.Message)
		}
		return domain.UpstreamResponse{}, c.base.recordProtocolFailure(ctx, req.RequestID, req.Model, raw, "upstream responses returned failed status", cause)
	}

	text := parsed.OutputText
	if text == "" {
		var b strings.Builder
		for _, item := range parsed.Output {
			if item.Type != "message" && item.Type != "" {
				continue
			}
			for _, part := range item.Content {
				if part.Type == "output_text" || part.Type == "text" {
					b.WriteString(part.Text)
				}
			}
		}
		text = b.String()
	}

	finishReason := "stop"
	if parsed.Status == "incomplete" && parsed.IncompleteDetails != nil && parsed.IncompleteDetails.Reason == "max_output_tokens" {
		finishReason = "length"
	}

	totalTokens := parsed.Usage.TotalTokens
	if totalTokens == 0 {
		totalTokens = parsed.Usage.InputTokens + parsed.Usage.OutputTokens
	}
	usage := domain.Usage{
		PromptTokens:     parsed.Usage.InputTokens,
		CompletionTokens: parsed.Usage.OutputTokens,
		TotalTokens:      totalTokens,
		CacheReadTokens:  parsed.Usage.InputTokensDetails.CachedTokens,
	}
	c.base.recordSuccess(ctx, req.RequestID, req.Model, raw, usage)

	return domain.UpstreamResponse{
		ID:             parsed.ID,
		Model:          parsed.Model,
		Text:           text,
		FinishReason:   finishReason,
		Usage:          usage,
		HTTPStatus:     raw.statusCode,
		HeadersLatency: raw.headersLatency,
		TotalLatency:   raw.totalLatency,
	}, nil
}
