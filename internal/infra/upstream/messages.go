package upstream

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type messagesClient struct {
	base *baseTransport
}

func (c *messagesClient) Protocol() domain.Protocol {
	return domain.ProtocolMessages
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicThinking struct {
	Type string `json:"type"`
}

type messagesPayload struct {
	Model         string             `json:"model"`
	MaxTokens     int                `json:"max_tokens"`
	System        string             `json:"system,omitempty"`
	Messages      []anthropicMessage `json:"messages"`
	Temperature   *float64           `json:"temperature,omitempty"`
	StopSequences []string           `json:"stop_sequences,omitempty"`
	Thinking      *anthropicThinking `json:"thinking,omitempty"`
	Stream        bool               `json:"stream"`
}

type messagesResponse struct {
	ID         string `json:"id"`
	Model      string `json:"model"`
	StopReason string `json:"stop_reason"`
	Content    []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Usage struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

func (c *messagesClient) Complete(ctx context.Context, req domain.UpstreamRequest) (domain.UpstreamResponse, error) {
	payload := messagesPayload{
		Model:     req.Model,
		MaxTokens: req.MaxTokens,
		System:    req.SystemPrompt,
		Messages: []anthropicMessage{
			{Role: "user", Content: req.UserPrompt},
		},
		Temperature:   req.Temperature,
		StopSequences: filterStopSequences(req.Stop),
		Stream:        false,
	}
	if req.DisableThinking {
		payload.Thinking = &anthropicThinking{Type: "disabled"}
	}

	headers := map[string]string{
		"anthropic-version": c.base.anthropicVersion,
	}

	raw, err := c.base.doJSON(ctx, req.RequestID, req.Model, payload, headers)
	if err != nil {
		return domain.UpstreamResponse{}, err
	}

	var parsed messagesResponse
	if err := json.Unmarshal(raw.body, &parsed); err != nil {
		return domain.UpstreamResponse{}, c.base.recordDecodeFailure(ctx, req.RequestID, req.Model, raw, err)
	}

	var textBuf strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			textBuf.WriteString(block.Text)
		}
	}

	// Anthropic Messages reports input_tokens excluding cached prompt tokens;
	// sum all input token buckets so prompt_tokens reflects full input size.
	promptTokens := parsed.Usage.InputTokens + parsed.Usage.CacheReadInputTokens + parsed.Usage.CacheCreationInputTokens
	usage := domain.Usage{
		PromptTokens:        promptTokens,
		CompletionTokens:    parsed.Usage.OutputTokens,
		TotalTokens:         promptTokens + parsed.Usage.OutputTokens,
		CacheReadTokens:     parsed.Usage.CacheReadInputTokens,
		CacheCreationTokens: parsed.Usage.CacheCreationInputTokens,
	}
	c.base.recordSuccess(ctx, req.RequestID, req.Model, raw, usage)

	return domain.UpstreamResponse{
		ID:             parsed.ID,
		Model:          parsed.Model,
		Text:           textBuf.String(),
		FinishReason:   mapAnthropicStopReason(parsed.StopReason),
		Usage:          usage,
		HTTPStatus:     raw.statusCode,
		HeadersLatency: raw.headersLatency,
		TotalLatency:   raw.totalLatency,
	}, nil
}

func mapAnthropicStopReason(reason string) string {
	switch reason {
	case "max_tokens":
		return "length"
	case "end_turn", "stop_sequence", "":
		return "stop"
	default:
		return reason
	}
}

// filterStopSequences removes whitespace-only entries that Anthropic rejects.
func filterStopSequences(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		if strings.TrimSpace(s) == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
