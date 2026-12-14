package upstream

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

const (
	DefaultMaxResponseBytes    = 4 * 1024 * 1024
	DefaultAnthropicVersion    = "2023-06-01"
	DefaultMaxIdleConnsPerHost = 32
)

// Config configures an outbound upstream protocol client.
type Config struct {
	Protocol             domain.Protocol
	EndpointURL          string
	APIKey               string
	AuthMode             domain.AuthMode
	AnthropicVersion     string
	ExtraHeaders         map[string]string
	AllowPrivateUpstream bool
	MaxIdleConnsPerHost  int
	MaxResponseBytes     int64
	HTTPClient           *http.Client
	Observer             domain.Observer
	Propagator           domain.TracePropagator
}

// NewHTTPClient creates an outbound *http.Client that disables automatic
// redirects and, when allowPrivate is false, resolves and pins only globally
// routable public IP addresses to prevent SSRF and DNS rebinding.
func NewHTTPClient(allowPrivate bool) *http.Client {
	return NewHTTPClientWithPool(allowPrivate, DefaultMaxIdleConnsPerHost)
}

// NewHTTPClientWithPool creates an outbound *http.Client with a connection pool
// sized for single-upstream concurrency while preserving SSRF and redirect protections.
func NewHTTPClientWithPool(allowPrivate bool, maxIdlePerHost int) *http.Client {
	if maxIdlePerHost < DefaultMaxIdleConnsPerHost {
		maxIdlePerHost = DefaultMaxIdleConnsPerHost
	}
	maxIdle := maxIdlePerHost * 2
	if maxIdle < 64 {
		maxIdle = 64
	}
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		MaxIdleConns:           maxIdle,
		MaxIdleConnsPerHost:    maxIdlePerHost,
		IdleConnTimeout:        60 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		ExpectContinueTimeout:  1 * time.Second,
		MaxResponseHeaderBytes: 32 * 1024,
	}
	if allowPrivate {
		tr.Proxy = http.ProxyFromEnvironment
		tr.DialContext = dialer.DialContext
	} else {
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, errors.New("invalid upstream address")
			}
			resolveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			ips, err := net.DefaultResolver.LookupIPAddr(resolveCtx, host)
			cancel()
			if err != nil || len(ips) == 0 {
				return nil, errors.New("upstream host resolution failed")
			}
			for _, ip := range ips {
				if !domain.IsPublicIP(ip.IP) {
					return nil, errors.New("upstream private or non-public address denied")
				}
			}
			var lastErr error
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, errors.New("upstream connection failed")
		}
	}

	return &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// NewClient constructs the concrete domain.UpstreamClient for cfg.Protocol.
func NewClient(cfg Config) (domain.UpstreamClient, error) {
	if !cfg.Protocol.Valid() {
		return nil, domain.NewConfigInvalidError("invalid upstream protocol", nil)
	}
	endpoint, err := domain.ResolveEndpointURL(cfg.EndpointURL, cfg.Protocol)
	if err != nil {
		return nil, err
	}
	if cfg.AuthMode == "" {
		cfg.AuthMode = domain.AuthAuto
	}
	if strings.TrimSpace(cfg.AnthropicVersion) == "" {
		cfg.AnthropicVersion = DefaultAnthropicVersion
	}
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = DefaultMaxResponseBytes
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = NewHTTPClientWithPool(cfg.AllowPrivateUpstream, cfg.MaxIdleConnsPerHost)
	}
	if cfg.Observer == nil {
		cfg.Observer = domain.NoopObserver{}
	}
	if cfg.Propagator == nil {
		cfg.Propagator = domain.NoopTracePropagator{}
	}

	base := &baseTransport{
		protocol:         cfg.Protocol,
		endpointURL:      endpoint,
		apiKey:           cfg.APIKey,
		authMode:         cfg.AuthMode,
		anthropicVersion: cfg.AnthropicVersion,
		extraHeaders:     cloneHeaders(cfg.ExtraHeaders),
		maxResponseBytes: cfg.MaxResponseBytes,
		httpClient:       cfg.HTTPClient,
		observer:         cfg.Observer,
		propagator:       cfg.Propagator,
	}

	switch cfg.Protocol {
	case domain.ProtocolCompletions:
		return &completionsClient{base: base}, nil
	case domain.ProtocolMessages:
		return &messagesClient{base: base}, nil
	case domain.ProtocolResponses:
		return &responsesClient{base: base}, nil
	case domain.ProtocolChatCompletions:
		return &chatCompletionsClient{base: base}, nil
	default:
		return nil, domain.NewConfigInvalidError("unsupported upstream protocol", nil)
	}
}

type baseTransport struct {
	protocol         domain.Protocol
	endpointURL      string
	apiKey           string
	authMode         domain.AuthMode
	anthropicVersion string
	extraHeaders     map[string]string
	maxResponseBytes int64
	httpClient       *http.Client
	observer         domain.Observer
	propagator       domain.TracePropagator
}

type rawCallResult struct {
	body           []byte
	statusCode     int
	headersLatency time.Duration
	totalLatency   time.Duration
}

func (b *baseTransport) doJSON(
	ctx context.Context,
	reqID string,
	model string,
	payload any,
	protocolHeaders map[string]string,
) (rawCallResult, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return rawCallResult{}, domain.NewInternalError("failed to marshal upstream request", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpointURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return rawCallResult{}, domain.NewConfigInvalidError("failed to build upstream HTTP request", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "llm2zeta")

	b.applyAuth(httpReq.Header)
	for k, v := range protocolHeaders {
		if k != "" && v != "" {
			httpReq.Header.Set(k, v)
		}
	}
	for k, v := range b.extraHeaders {
		if k != "" && v != "" && !isProtectedTransportHeader(k) {
			httpReq.Header.Set(k, v)
		}
	}

	spanCtx, endSpan := b.propagator.StartClientSpan(ctx, "upstream."+string(b.protocol), httpReq.Header)
	defer endSpan()
	httpReq = httpReq.WithContext(spanCtx)

	start := time.Now()
	resp, err := b.httpClient.Do(httpReq)
	headersLatency := time.Since(start)
	if err != nil {
		totalLatency := time.Since(start)
		domErr := classifyTransportError(ctx, err)
		b.observer.RecordUpstreamCall(spanCtx, domain.UpstreamCallEvent{
			RequestID:      reqID,
			Protocol:       b.protocol,
			Model:          model,
			HeadersLatency: headersLatency,
			TotalLatency:   totalLatency,
			Outcome:        "failure",
			ErrorCode:      domErr.Code,
			Cause:          err,
		})
		return rawCallResult{}, domErr
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, b.maxResponseBytes+1)
	respBody, readErr := io.ReadAll(limited)
	totalLatency := time.Since(start)
	if readErr != nil {
		domErr := classifyTransportError(ctx, readErr)
		b.observer.RecordUpstreamCall(spanCtx, domain.UpstreamCallEvent{
			RequestID:      reqID,
			Protocol:       b.protocol,
			Model:          model,
			HTTPStatus:     resp.StatusCode,
			HeadersLatency: headersLatency,
			TotalLatency:   totalLatency,
			Outcome:        "failure",
			ErrorCode:      domErr.Code,
			Cause:          readErr,
		})
		return rawCallResult{}, domErr
	}

	if int64(len(respBody)) > b.maxResponseBytes {
		domErr := domain.NewUpstreamError("upstream response exceeded size limit", resp.StatusCode, errors.New("response body too large"))
		b.observer.RecordUpstreamCall(spanCtx, domain.UpstreamCallEvent{
			RequestID:      reqID,
			Protocol:       b.protocol,
			Model:          model,
			HTTPStatus:     resp.StatusCode,
			HeadersLatency: headersLatency,
			TotalLatency:   totalLatency,
			Outcome:        "failure",
			ErrorCode:      domErr.Code,
			Cause:          domErr.Cause,
		})
		return rawCallResult{}, domErr
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		cause := fmt.Errorf("upstream status %d", resp.StatusCode)
		if len(respBody) > 0 {
			snippet := respBody
			if len(snippet) > 512 {
				snippet = snippet[:512]
			}
			cause = fmt.Errorf("upstream status %d: %s", resp.StatusCode, string(snippet))
		}
		domErr := domain.NewUpstreamError(fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode), resp.StatusCode, cause)
		b.observer.RecordUpstreamCall(spanCtx, domain.UpstreamCallEvent{
			RequestID:      reqID,
			Protocol:       b.protocol,
			Model:          model,
			HTTPStatus:     resp.StatusCode,
			HeadersLatency: headersLatency,
			TotalLatency:   totalLatency,
			Outcome:        "failure",
			ErrorCode:      domErr.Code,
			Cause:          cause,
		})
		return rawCallResult{}, domErr
	}

	return rawCallResult{
		body:           respBody,
		statusCode:     resp.StatusCode,
		headersLatency: headersLatency,
		totalLatency:   totalLatency,
	}, nil
}

func (b *baseTransport) recordSuccess(ctx context.Context, reqID, model string, raw rawCallResult, usage domain.Usage) {
	b.observer.RecordUpstreamCall(ctx, domain.UpstreamCallEvent{
		RequestID:           reqID,
		Protocol:            b.protocol,
		Model:               model,
		HTTPStatus:          raw.statusCode,
		HeadersLatency:      raw.headersLatency,
		TotalLatency:        raw.totalLatency,
		PromptTokens:        usage.PromptTokens,
		CompletionTokens:    usage.CompletionTokens,
		CacheReadTokens:     usage.CacheReadTokens,
		CacheCreationTokens: usage.CacheCreationTokens,
		Outcome:             "success",
	})
}

func (b *baseTransport) recordDecodeFailure(ctx context.Context, reqID, model string, raw rawCallResult, err error) *domain.Error {
	return b.recordProtocolFailure(ctx, reqID, model, raw, "invalid JSON response from upstream", err)
}

func (b *baseTransport) recordProtocolFailure(ctx context.Context, reqID, model string, raw rawCallResult, publicMsg string, cause error) *domain.Error {
	domErr := domain.NewUpstreamError(publicMsg, raw.statusCode, cause)
	b.observer.RecordUpstreamCall(ctx, domain.UpstreamCallEvent{
		RequestID:      reqID,
		Protocol:       b.protocol,
		Model:          model,
		HTTPStatus:     raw.statusCode,
		HeadersLatency: raw.headersLatency,
		TotalLatency:   raw.totalLatency,
		Outcome:        "failure",
		ErrorCode:      domErr.Code,
		Cause:          cause,
	})
	return domErr
}

func isProtectedTransportHeader(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "host", "content-length", "transfer-encoding", "connection", "te", "trailer", "upgrade":
		return true
	default:
		return false
	}
}

func (b *baseTransport) applyAuth(h http.Header) {
	if b.apiKey == "" || b.authMode == domain.AuthNone {
		return
	}
	switch b.authMode {
	case domain.AuthBearer:
		h.Set("Authorization", "Bearer "+b.apiKey)
	case domain.AuthXAPIKey:
		h.Set("x-api-key", b.apiKey)
	default: // AuthAuto
		if b.protocol == domain.ProtocolMessages {
			h.Set("x-api-key", b.apiKey)
		} else {
			h.Set("Authorization", "Bearer "+b.apiKey)
		}
	}
}

func classifyTransportError(ctx context.Context, err error) *domain.Error {
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return domain.NewCanceledError(err)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return domain.NewUpstreamTimeoutError(err)
	}
	return domain.NewUpstreamError("upstream network request failed", 0, err)
}

func cloneHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
