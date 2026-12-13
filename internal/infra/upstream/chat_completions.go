package upstream

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type chatCompletionsClient struct {
	base *baseTransport
}

func (c *chatCompletionsClient) Protocol() domain.Protocol {
	return domain.ProtocolChatCompletions
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionsPayload struct {
	Model           string        `json:"model"`
	Messages        []chatMessage `json:"messages"`
	MaxTokens       int           `json:"max_tokens,omitempty"`
	Temperature     *float64      `json:"temperature,omitempty"`
	Stop            []string      `json:"stop,omitempty"`
	ReasoningEffort string        `json:"reasoning_effort,omitempty"`
	Stream          bool          `json:"stream"`
}

type chatCompletionsResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		TotalTokens         int `json:"total_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

func (c *chatCompletionsClient) Complete(ctx context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
	msgs := make([]chatMessage, 0, 2)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		msgs = append(msgs, chatMessage{Role: "system", Content: req.SystemPrompt})
	}
	msgs = append(msgs, chatMessage{Role: "user", Content: req.UserPrompt})

	payload := chatCompletionsPayload{
		Model:           req.Model,
		Messages:        msgs,
		MaxTokens:       req.MaxTokens,
		Temperature:     req.Temperature,
		Stop:            req.Stop,
		ReasoningEffort: strings.TrimSpace(req.ReasoningEffort),
		Stream:          false,
	}

	raw, err := c.base.doJSON(ctx, req.RequestID, req.Model, payload, nil)
	if err != nil {
		return domain.UpstreamResponse{}, err
	}

	var parsed chatCompletionsResponse
	if err := json.Unmarshal(raw.body, &parsed); err != nil {
		return domain.UpstreamResponse{}, c.base.recordDecodeFailure(ctx, req.RequestID, req.Model, raw, err)
	}

	var text, finishReason string
	if len(parsed.Choices) > 0 {
		text = parsed.Choices[0].Message.Content
		finishReason = parsed.Choices[0].FinishReason
	}
	usage := domain.Usage{
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
		TotalTokens:      parsed.Usage.TotalTokens,
		CacheReadTokens:  parsed.Usage.PromptTokensDetails.CachedTokens,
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
