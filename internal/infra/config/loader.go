package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

// Config is the validated runtime configuration for the llm2zeta service.
type Config struct {
	ListenAddr           string            `yaml:"listen"`
	InboundAPIKey        string            `yaml:"inbound_api_key"`
	Protocol             domain.Protocol   `yaml:"protocol"`
	UpstreamURL          string            `yaml:"upstream_url"`
	EndpointURL          string            `yaml:"-"`
	Model                string            `yaml:"model"`
	ForceModel           bool              `yaml:"force_model"`
	APIKey               string            `yaml:"api_key"`
	AuthMode             domain.AuthMode   `yaml:"auth_mode"`
	AnthropicVersion     string            `yaml:"anthropic_version"`
	ExtraHeaders         map[string]string `yaml:"extra_headers"`
	SystemPrompt         string            `yaml:"system_prompt"`
	DefaultMaxTokens     int               `yaml:"max_tokens"`
	MaxAllowedTokens     int               `yaml:"max_allowed_tokens"`
	Temperature          *float64          `yaml:"temperature"`
	DisableThinking      bool              `yaml:"disable_thinking"`
	ReasoningEffort      string            `yaml:"reasoning_effort"`
	UpstreamTimeout      time.Duration     `yaml:"upstream_timeout"`
	MaxConcurrency       int               `yaml:"max_concurrency"`
	MaxBodyBytes         int64             `yaml:"max_body_bytes"`
	DrainGrace           time.Duration     `yaml:"drain_grace"`
	AllowPrivateUpstream bool              `yaml:"allow_private_upstream"`
	LogLevel             string            `yaml:"log_level"`
	Environment          string            `yaml:"environment"`
	PprofAddr            string            `yaml:"pprof_addr"`
	ConfigFile           string            `yaml:"-"`
}

// Overrides carries explicit CLI flag values (highest precedence).
type Overrides struct {
	ConfigFile           string
	ListenAddr           *string
	InboundAPIKey        *string
	Protocol             *string
	UpstreamURL          *string
	Model                *string
	ForceModel           *bool
	APIKey               *string
	AuthMode             *string
	AnthropicVersion     *string
	SystemPrompt         *string
	SystemPromptFile     *string
	DefaultMaxTokens     *int
	MaxAllowedTokens     *int
	Temperature          *float64
	DisableThinking      *bool
	ReasoningEffort      *string
	UpstreamTimeout      *time.Duration
	MaxConcurrency       *int
	MaxBodyBytes         *int64
	DrainGrace           *time.Duration
	AllowPrivateUpstream *bool
	LogLevel             *string
	Environment          *string
	PprofAddr            *string
}

type rawYAMLConfig struct {
	ListenAddr           *string           `yaml:"listen"`
	InboundAPIKey        *string           `yaml:"inbound_api_key"`
	Protocol             *string           `yaml:"protocol"`
	UpstreamURL          *string           `yaml:"upstream_url"`
	Model                *string           `yaml:"model"`
	ForceModel           *bool             `yaml:"force_model"`
	APIKey               *string           `yaml:"api_key"`
	AuthMode             *string           `yaml:"auth_mode"`
	AnthropicVersion     *string           `yaml:"anthropic_version"`
	ExtraHeaders         map[string]string `yaml:"extra_headers"`
	SystemPrompt         *string           `yaml:"system_prompt"`
	SystemPromptFile     *string           `yaml:"system_prompt_file"`
	DefaultMaxTokens     *int              `yaml:"max_tokens"`
	MaxAllowedTokens     *int              `yaml:"max_allowed_tokens"`
	Temperature          *float64          `yaml:"temperature"`
	DisableThinking      *bool             `yaml:"disable_thinking"`
	ReasoningEffort      *string           `yaml:"reasoning_effort"`
	UpstreamTimeout      *string           `yaml:"upstream_timeout"`
	MaxConcurrency       *int              `yaml:"max_concurrency"`
	MaxBodyBytes         *int64            `yaml:"max_body_bytes"`
	DrainGrace           *string           `yaml:"drain_grace"`
	AllowPrivateUpstream *bool             `yaml:"allow_private_upstream"`
	LogLevel             *string           `yaml:"log_level"`
	Environment          *string           `yaml:"environment"`
	PprofAddr            *string           `yaml:"pprof_addr"`
}

// Load merges configuration in strict precedence order:
// CLI Overrides > Environment Variables > YAML File > Safe Defaults.
func Load(ov Overrides, lookupEnv func(string) (string, bool)) (Config, error) {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}

	cfg := Config{
		ListenAddr:       "127.0.0.1:8787",
		ForceModel:       true,
		AuthMode:         domain.AuthAuto,
		AnthropicVersion: "2023-06-01",
		DefaultMaxTokens: 512,
		MaxAllowedTokens: 4096,
		DisableThinking:  true,
		UpstreamTimeout:  15 * time.Second,
		MaxConcurrency:   8,
		MaxBodyBytes:     2 * 1024 * 1024,
		DrainGrace:       2 * time.Second,
		LogLevel:         "info",
		Environment:      "local",
	}

	var allowPrivateSet bool
	var protocolStr string
	var authModeStr string
	var promptFile string

	// 1. Optional YAML file (explicit or auto-discovered)
	cfgPath := strings.TrimSpace(ov.ConfigFile)
	if cfgPath == "" {
		if v, ok := lookupEnv("LLM2ZETA_CONFIG"); ok && strings.TrimSpace(v) != "" {
			cfgPath = strings.TrimSpace(v)
		} else {
			cfgPath = discoverDefaultConfigFile(lookupEnv)
		}
	}
	if cfgPath != "" {
		data, err := os.ReadFile(cfgPath)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError(fmt.Sprintf("failed to read config file %q", cfgPath), err)
		}
		expanded := expandEnvPlaceholders(string(data), lookupEnv)
		var raw rawYAMLConfig
		if err := yaml.Unmarshal([]byte(expanded), &raw); err != nil {
			return Config{}, domain.NewConfigInvalidError(fmt.Sprintf("invalid YAML config file %q", cfgPath), err)
		}
		cfg.ConfigFile = cfgPath
		if raw.ListenAddr != nil {
			cfg.ListenAddr = strings.TrimSpace(*raw.ListenAddr)
		}
		if raw.InboundAPIKey != nil {
			cfg.InboundAPIKey = *raw.InboundAPIKey
		}
		if raw.Protocol != nil {
			protocolStr = strings.TrimSpace(*raw.Protocol)
		}
		if raw.UpstreamURL != nil {
			cfg.UpstreamURL = strings.TrimSpace(*raw.UpstreamURL)
		}
		if raw.Model != nil {
			cfg.Model = strings.TrimSpace(*raw.Model)
		}
		if raw.ForceModel != nil {
			cfg.ForceModel = *raw.ForceModel
		}
		if raw.APIKey != nil {
			cfg.APIKey = *raw.APIKey
		}
		if raw.AuthMode != nil {
			authModeStr = strings.TrimSpace(*raw.AuthMode)
		}
		if raw.AnthropicVersion != nil && strings.TrimSpace(*raw.AnthropicVersion) != "" {
			cfg.AnthropicVersion = strings.TrimSpace(*raw.AnthropicVersion)
		}
		if len(raw.ExtraHeaders) > 0 {
			cfg.ExtraHeaders = make(map[string]string, len(raw.ExtraHeaders))
			for k, v := range raw.ExtraHeaders {
				cfg.ExtraHeaders[k] = v
			}
		}
		if raw.SystemPrompt != nil {
			cfg.SystemPrompt = *raw.SystemPrompt
		}
		if raw.SystemPromptFile != nil {
			promptFile = strings.TrimSpace(*raw.SystemPromptFile)
		}
		if raw.DefaultMaxTokens != nil {
			cfg.DefaultMaxTokens = *raw.DefaultMaxTokens
		}
		if raw.MaxAllowedTokens != nil {
			cfg.MaxAllowedTokens = *raw.MaxAllowedTokens
		}
		if raw.Temperature != nil {
			v := *raw.Temperature
			cfg.Temperature = &v
		}
		if raw.DisableThinking != nil {
			cfg.DisableThinking = *raw.DisableThinking
		}
		if raw.ReasoningEffort != nil {
			cfg.ReasoningEffort = strings.TrimSpace(*raw.ReasoningEffort)
		}
		if raw.UpstreamTimeout != nil && strings.TrimSpace(*raw.UpstreamTimeout) != "" {
			d, err := time.ParseDuration(strings.TrimSpace(*raw.UpstreamTimeout))
			if err != nil {
				return Config{}, domain.NewConfigInvalidError("invalid upstream_timeout duration in config", err)
			}
			cfg.UpstreamTimeout = d
		}
		if raw.MaxConcurrency != nil {
			cfg.MaxConcurrency = *raw.MaxConcurrency
		}
		if raw.MaxBodyBytes != nil {
			cfg.MaxBodyBytes = *raw.MaxBodyBytes
		}
		if raw.DrainGrace != nil && strings.TrimSpace(*raw.DrainGrace) != "" {
			d, err := time.ParseDuration(strings.TrimSpace(*raw.DrainGrace))
			if err != nil {
				return Config{}, domain.NewConfigInvalidError("invalid drain_grace duration in config", err)
			}
			cfg.DrainGrace = d
		}
		if raw.AllowPrivateUpstream != nil {
			cfg.AllowPrivateUpstream = *raw.AllowPrivateUpstream
			allowPrivateSet = true
		}
		if raw.LogLevel != nil && strings.TrimSpace(*raw.LogLevel) != "" {
			cfg.LogLevel = strings.TrimSpace(*raw.LogLevel)
		}
		if raw.Environment != nil && strings.TrimSpace(*raw.Environment) != "" {
			cfg.Environment = strings.TrimSpace(*raw.Environment)
		}
		if raw.PprofAddr != nil {
			cfg.PprofAddr = strings.TrimSpace(*raw.PprofAddr)
		}
	}

	// 2. Environment variables
	envStr := func(key string) (string, bool) {
		v, ok := lookupEnv(key)
		if !ok || strings.TrimSpace(v) == "" {
			return "", false
		}
		return strings.TrimSpace(v), true
	}

	if v, ok := envStr("LLM2ZETA_LISTEN"); ok {
		cfg.ListenAddr = v
	} else if v, ok := envStr("PORT"); ok {
		cfg.ListenAddr = ":" + v
	}
	if v, ok := lookupEnv("LLM2ZETA_INBOUND_API_KEY"); ok && v != "" {
		cfg.InboundAPIKey = v
	}
	if v, ok := envStr("LLM2ZETA_PROTOCOL"); ok {
		protocolStr = v
	}
	if v, ok := envStr("LLM2ZETA_UPSTREAM_URL"); ok {
		cfg.UpstreamURL = v
	}
	if v, ok := envStr("LLM2ZETA_MODEL"); ok {
		cfg.Model = v
	}
	if v, ok := envStr("LLM2ZETA_FORCE_MODEL"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_FORCE_MODEL", err)
		}
		cfg.ForceModel = b
	}
	if v, ok := lookupEnv("LLM2ZETA_API_KEY"); ok && v != "" {
		cfg.APIKey = v
	}
	if v, ok := envStr("LLM2ZETA_AUTH_MODE"); ok {
		authModeStr = v
	}
	if v, ok := envStr("LLM2ZETA_ANTHROPIC_VERSION"); ok {
		cfg.AnthropicVersion = v
	}
	if v, ok := lookupEnv("LLM2ZETA_SYSTEM_PROMPT"); ok && v != "" {
		cfg.SystemPrompt = v
	}
	if v, ok := envStr("LLM2ZETA_SYSTEM_PROMPT_FILE"); ok {
		promptFile = v
	}
	if v, ok := envStr("LLM2ZETA_MAX_TOKENS"); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_MAX_TOKENS", err)
		}
		cfg.DefaultMaxTokens = n
	}
	if v, ok := envStr("LLM2ZETA_MAX_ALLOWED_TOKENS"); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_MAX_ALLOWED_TOKENS", err)
		}
		cfg.MaxAllowedTokens = n
	}
	if v, ok := envStr("LLM2ZETA_TEMPERATURE"); ok {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_TEMPERATURE", err)
		}
		cfg.Temperature = &f
	}
	if v, ok := envStr("LLM2ZETA_DISABLE_THINKING"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_DISABLE_THINKING", err)
		}
		cfg.DisableThinking = b
	}
	if v, ok := envStr("LLM2ZETA_REASONING_EFFORT"); ok {
		cfg.ReasoningEffort = v
	}
	if v, ok := envStr("LLM2ZETA_UPSTREAM_TIMEOUT"); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_UPSTREAM_TIMEOUT", err)
		}
		cfg.UpstreamTimeout = d
	}
	if v, ok := envStr("LLM2ZETA_MAX_CONCURRENCY"); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_MAX_CONCURRENCY", err)
		}
		cfg.MaxConcurrency = n
	}
	if v, ok := envStr("LLM2ZETA_MAX_BODY_BYTES"); ok {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_MAX_BODY_BYTES", err)
		}
		cfg.MaxBodyBytes = n
	}
	if v, ok := envStr("LLM2ZETA_DRAIN_GRACE"); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_DRAIN_GRACE", err)
		}
		cfg.DrainGrace = d
	}
	if v, ok := envStr("LLM2ZETA_ALLOW_PRIVATE_UPSTREAM"); ok {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError("invalid LLM2ZETA_ALLOW_PRIVATE_UPSTREAM", err)
		}
		cfg.AllowPrivateUpstream = b
		allowPrivateSet = true
	}
	if v, ok := envStr("LOG_LEVEL"); ok {
		cfg.LogLevel = v
	}
	if v, ok := envStr("LLM2ZETA_LOG_LEVEL"); ok {
		cfg.LogLevel = v
	}
	if v, ok := envStr("LLM2ZETA_ENV"); ok {
		cfg.Environment = v
	}
	if v, ok := envStr("PPROF_ADDR"); ok {
		cfg.PprofAddr = v
	}
	if v, ok := envStr("LLM2ZETA_PPROF_ADDR"); ok {
		cfg.PprofAddr = v
	}

	// 3. Explicit CLI flag overrides
	if ov.ListenAddr != nil {
		cfg.ListenAddr = strings.TrimSpace(*ov.ListenAddr)
	}
	if ov.InboundAPIKey != nil {
		cfg.InboundAPIKey = *ov.InboundAPIKey
	}
	if ov.Protocol != nil {
		protocolStr = strings.TrimSpace(*ov.Protocol)
	}
	if ov.UpstreamURL != nil {
		cfg.UpstreamURL = strings.TrimSpace(*ov.UpstreamURL)
	}
	if ov.Model != nil {
		cfg.Model = strings.TrimSpace(*ov.Model)
	}
	if ov.ForceModel != nil {
		cfg.ForceModel = *ov.ForceModel
	}
	if ov.APIKey != nil {
		cfg.APIKey = *ov.APIKey
	}
	if ov.AuthMode != nil {
		authModeStr = strings.TrimSpace(*ov.AuthMode)
	}
	if ov.AnthropicVersion != nil {
		cfg.AnthropicVersion = strings.TrimSpace(*ov.AnthropicVersion)
	}
	if ov.SystemPrompt != nil {
		cfg.SystemPrompt = *ov.SystemPrompt
	}
	if ov.SystemPromptFile != nil {
		promptFile = strings.TrimSpace(*ov.SystemPromptFile)
	}
	if ov.DefaultMaxTokens != nil {
		cfg.DefaultMaxTokens = *ov.DefaultMaxTokens
	}
	if ov.MaxAllowedTokens != nil {
		cfg.MaxAllowedTokens = *ov.MaxAllowedTokens
	}
	if ov.Temperature != nil {
		v := *ov.Temperature
		cfg.Temperature = &v
	}
	if ov.DisableThinking != nil {
		cfg.DisableThinking = *ov.DisableThinking
	}
	if ov.ReasoningEffort != nil {
		cfg.ReasoningEffort = strings.TrimSpace(*ov.ReasoningEffort)
	}
	if ov.UpstreamTimeout != nil {
		cfg.UpstreamTimeout = *ov.UpstreamTimeout
	}
	if ov.MaxConcurrency != nil {
		cfg.MaxConcurrency = *ov.MaxConcurrency
	}
	if ov.MaxBodyBytes != nil {
		cfg.MaxBodyBytes = *ov.MaxBodyBytes
	}
	if ov.DrainGrace != nil {
		cfg.DrainGrace = *ov.DrainGrace
	}
	if ov.AllowPrivateUpstream != nil {
		cfg.AllowPrivateUpstream = *ov.AllowPrivateUpstream
		allowPrivateSet = true
	}
	if ov.LogLevel != nil {
		cfg.LogLevel = strings.TrimSpace(*ov.LogLevel)
	}
	if ov.Environment != nil {
		cfg.Environment = strings.TrimSpace(*ov.Environment)
	}
	if ov.PprofAddr != nil {
		cfg.PprofAddr = strings.TrimSpace(*ov.PprofAddr)
	}

	if promptFile != "" && cfg.SystemPrompt == "" {
		b, err := os.ReadFile(promptFile)
		if err != nil {
			return Config{}, domain.NewConfigInvalidError(fmt.Sprintf("failed to read system prompt file %q", promptFile), err)
		}
		cfg.SystemPrompt = string(b)
	}

	// Infer protocol from endpoint URL suffix when not explicitly specified.
	if protocolStr == "" {
		protocolStr = inferProtocolFromURL(cfg.UpstreamURL)
	}
	proto, err := domain.ParseProtocol(protocolStr)
	if err != nil {
		return Config{}, err
	}
	cfg.Protocol = proto

	authMode, err := domain.ParseAuthMode(authModeStr)
	if err != nil {
		return Config{}, err
	}
	cfg.AuthMode = authMode

	endpoint, err := domain.ResolveEndpointURL(cfg.UpstreamURL, cfg.Protocol)
	if err != nil {
		return Config{}, err
	}
	cfg.EndpointURL = endpoint

	if !allowPrivateSet {
		cfg.AllowPrivateUpstream = isLoopbackListenAddr(cfg.ListenAddr)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate verifies core invariants on the merged configuration.
func (c Config) Validate() error {
	if strings.TrimSpace(c.ListenAddr) == "" {
		return domain.NewConfigInvalidError("listen address is required", nil)
	}
	if !c.Protocol.Valid() {
		return domain.NewConfigInvalidError("valid upstream protocol is required", nil)
	}
	if strings.TrimSpace(c.EndpointURL) == "" {
		return domain.NewConfigInvalidError("upstream URL is required", nil)
	}
	if c.DefaultMaxTokens <= 0 {
		return domain.NewConfigInvalidError("max_tokens must be positive", nil)
	}
	if c.MaxAllowedTokens < c.DefaultMaxTokens {
		return domain.NewConfigInvalidError("max_allowed_tokens must be >= max_tokens", nil)
	}
	if c.UpstreamTimeout <= 0 {
		return domain.NewConfigInvalidError("upstream_timeout must be positive", nil)
	}
	if c.MaxConcurrency < 0 {
		return domain.NewConfigInvalidError("max_concurrency must be non-negative", nil)
	}
	if c.Temperature != nil && (*c.Temperature < 0 || *c.Temperature > 2) {
		return domain.NewConfigInvalidError("temperature must be between 0 and 2", nil)
	}
	if c.MaxBodyBytes <= 0 {
		return domain.NewConfigInvalidError("max_body_bytes must be positive", nil)
	}
	if c.DrainGrace < 0 {
		return domain.NewConfigInvalidError("drain_grace must be non-negative", nil)
	}
	return nil
}

func inferProtocolFromURL(rawURL string) string {
	clean := strings.TrimRight(strings.ToLower(strings.TrimSpace(rawURL)), "/")
	switch {
	case strings.HasSuffix(clean, "/messages"):
		return string(domain.ProtocolMessages)
	case strings.HasSuffix(clean, "/responses"):
		return string(domain.ProtocolResponses)
	case strings.HasSuffix(clean, "/chat/completions"):
		return string(domain.ProtocolChatCompletions)
	case strings.HasSuffix(clean, "/completions"):
		return string(domain.ProtocolCompletions)
	default:
		return string(domain.ProtocolCompletions)
	}
}

func isLoopbackListenAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func discoverDefaultConfigFile(lookupEnv func(string) (string, bool)) string {
	candidates := []string{"llm2zeta.yaml", "llm2zeta.yml"}
	if xdg, ok := lookupEnv("XDG_CONFIG_HOME"); ok && strings.TrimSpace(xdg) != "" {
		candidates = append(candidates, filepath.Join(strings.TrimSpace(xdg), "llm2zeta", "config.yaml"))
	}
	if home, ok := lookupEnv("HOME"); ok && strings.TrimSpace(home) != "" {
		candidates = append(candidates, filepath.Join(strings.TrimSpace(home), ".config", "llm2zeta", "config.yaml"))
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

var envPlaceholderRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandEnvPlaceholders expands strictly ${VAR_NAME} placeholders while leaving
// bare $ characters (such as secrets or prompt literals) completely untouched.
func expandEnvPlaceholders(s string, lookupEnv func(string) (string, bool)) string {
	return envPlaceholderRe.ReplaceAllStringFunc(s, func(match string) string {
		key := match[2 : len(match)-1]
		if v, ok := lookupEnv(key); ok {
			return v
		}
		return ""
	})
}
