package upstream

import (
	"context"
	"encoding/json"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type completionsClient struct {
	base *baseTransport
}

func (c *completionsClient) Protocol() domain.Protocol {
	return domain.ProtocolCompletions
}

type completionsPayload struct {
	Model       string   `json:"model"`
	Prompt      string   `json:"prompt"`
	MaxTokens   int      `json:"max_tokens,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
	Stop        []string `json:"stop,omitempty"`
	Stream      bool     `json:"stream"`
}

type completionsResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Text         string `json:"text"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func (c *completionsClient) Complete(ctx context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
	payload := completionsPayload{
		Model:       req.Model,
		Prompt:      req.RawPrompt,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stop:        req.Stop,
		Stream:      false,
	}

	raw, err := c.base.doJSON(ctx, req.RequestID, req.Model, payload, nil)
	if err != nil {
		return domain.UpstreamResponse{}, err
	}

	var parsed completionsResponse
	if err := json.Unmarshal(raw.body, &parsed); err != nil {
		return domain.UpstreamResponse{}, c.base.recordDecodeFailure(ctx, req.RequestID, req.Model, raw, err)
	}

	var text, finishReason string
	if len(parsed.Choices) > 0 {
		text = parsed.Choices[0].Text
		finishReason = parsed.Choices[0].FinishReason
	}
	usage := domain.Usage{
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
		TotalTokens:      parsed.Usage.TotalTokens,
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
