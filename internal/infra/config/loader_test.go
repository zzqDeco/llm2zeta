package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/domain"
	"github.com/zzqDeco/llm2zeta/internal/infra/config"
)

func TestLoadPrecedenceAndInference(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	yamlContent := `
listen: 127.0.0.1:9001
protocol: messages
upstream_url: https://ark.cn-beijing.volces.com/api/plan
model: kimi-k3
api_key: ${TEST_UPSTREAM_KEY}
max_tokens: 300
disable_thinking: true
`
	if err := os.WriteFile(cfgPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	envMap := map[string]string{
		"TEST_UPSTREAM_KEY": "ark-from-env",
		"LLM2ZETA_MODEL":    "deepseek-v4.1-flash",
	}
	lookup := func(k string) (string, bool) {
		v, ok := envMap[k]
		return v, ok
	}

	flagTimeout := 9 * time.Second
	cfg, err := config.Load(config.Overrides{
		ConfigFile:      cfgPath,
		UpstreamTimeout: &flagTimeout,
	}, lookup)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.ListenAddr != "127.0.0.1:9001" {
		t.Fatalf("ListenAddr = %q", cfg.ListenAddr)
	}
	if cfg.Protocol != domain.ProtocolMessages {
		t.Fatalf("Protocol = %q", cfg.Protocol)
	}
	if cfg.EndpointURL != "https://ark.cn-beijing.volces.com/api/plan/v1/messages" {
		t.Fatalf("EndpointURL = %q", cfg.EndpointURL)
	}
	if cfg.Model != "deepseek-v4.1-flash" {
		t.Fatalf("expected env override for model, got %q", cfg.Model)
	}
	if cfg.APIKey != "ark-from-env" {
		t.Fatalf("expected expanded YAML placeholder key")
	}
	if cfg.UpstreamTimeout != 9*time.Second {
		t.Fatalf("expected flag override for timeout, got %v", cfg.UpstreamTimeout)
	}
	if !cfg.AllowPrivateUpstream {
		t.Fatalf("expected loopback listen to default allow_private_upstream=true")
	}
}

func TestRemoteListenDefaultsPrivateUpstreamDenied(t *testing.T) {
	lookup := func(k string) (string, bool) {
		m := map[string]string{
			"LLM2ZETA_LISTEN":       "0.0.0.0:8080",
			"LLM2ZETA_UPSTREAM_URL": "https://api.openai.com/v1/responses",
			"LLM2ZETA_MODEL":        "gpt-4.1-mini",
		}
		v, ok := m[k]
		return v, ok
	}

	cfg, err := config.Load(config.Overrides{}, lookup)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Protocol != domain.ProtocolResponses {
		t.Fatalf("expected inferred ProtocolResponses, got %q", cfg.Protocol)
	}
	if cfg.AllowPrivateUpstream {
		t.Fatalf("expected non-loopback listen to default allow_private_upstream=false")
	}
}

func TestYAMLPreservesLiteralDollarSignsAndValidationBounds(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	yamlContent := `
listen: 127.0.0.1:8787
protocol: messages
upstream_url: https://api.example.com/v1/messages
model: test-model
api_key: "prefix-${REAL_ENV}-literal-$notanenv-$1"
system_prompt: "Keep $HOME and $1 literal"
`
	if err := os.WriteFile(cfgPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	lookup := func(k string) (string, bool) {
		if k == "REAL_ENV" {
			return "EXPANDED", true
		}
		return "", false
	}

	cfg, err := config.Load(config.Overrides{ConfigFile: cfgPath}, lookup)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.APIKey != "prefix-EXPANDED-literal-$notanenv-$1" {
		t.Fatalf("APIKey corrupted by bare dollar expansion: %q", cfg.APIKey)
	}
	if cfg.SystemPrompt != "Keep $HOME and $1 literal" {
		t.Fatalf("SystemPrompt corrupted by bare dollar expansion: %q", cfg.SystemPrompt)
	}

	negConc := -1
	if _, err := config.Load(config.Overrides{ConfigFile: cfgPath, MaxConcurrency: &negConc}, lookup); err == nil {
		t.Fatalf("expected negative max_concurrency to fail validation")
	}
	badTemp := 2.5
	if _, err := config.Load(config.Overrides{ConfigFile: cfgPath, Temperature: &badTemp}, lookup); err == nil {
		t.Fatalf("expected out-of-range temperature to fail validation")
	}
}
