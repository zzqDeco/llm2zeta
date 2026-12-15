package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

func runInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("llm2zeta init", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		protocolStr string
		upstreamURL string
		model       string
		listenAddr  string
		outputPath  string
		force       bool
	)

	fs.StringVar(&protocolStr, "protocol", "messages", "Upstream protocol: completions | messages | responses | chat_completions")
	fs.StringVar(&upstreamURL, "upstream-url", "", "Upstream base URL or full endpoint URL")
	fs.StringVar(&model, "model", "your-model", "Default upstream model identifier")
	fs.StringVar(&listenAddr, "listen", "127.0.0.1:8787", "HTTP listen address")
	fs.StringVar(&outputPath, "output", "", "Config file path (default ~/.config/llm2zeta/config.yaml; use '-' for stdout)")
	fs.StringVar(&outputPath, "o", "", "Config file path (shorthand)")
	fs.BoolVar(&force, "force", false, "Overwrite existing config file")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: llm2zeta init [flags]")
		fmt.Fprintln(stderr, "\nGenerates a protocol-specific YAML configuration file (mode 0600).")
		fmt.Fprintln(stderr, "Flags:")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	proto, err := domain.ParseProtocol(protocolStr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	listenAddr = strings.TrimSpace(listenAddr)
	if listenAddr == "" || hasControlChar(listenAddr) {
		fmt.Fprintln(stderr, "error: --listen must be a valid host:port without control characters")
		return 2
	}

	model = strings.TrimSpace(model)
	if model == "" || hasControlChar(model) {
		fmt.Fprintln(stderr, "error: --model must be non-empty without control characters")
		return 2
	}

	upstreamURL = strings.TrimSpace(upstreamURL)
	if upstreamURL == "" {
		upstreamURL = defaultProtocolURL(proto)
	} else {
		if hasControlChar(upstreamURL) {
			fmt.Fprintln(stderr, "error: --upstream-url must not contain control characters")
			return 2
		}
		if _, err := domain.ResolveEndpointURL(upstreamURL, proto); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
	}

	content := renderInitConfig(proto, listenAddr, upstreamURL, model)

	if strings.TrimSpace(outputPath) == "-" {
		fmt.Fprint(stdout, content)
		return 0
	}

	targetPath := strings.TrimSpace(outputPath)
	if targetPath == "" {
		var err error
		targetPath, err = defaultUserConfigPath(os.LookupEnv)
		if err != nil {
			fmt.Fprintf(stderr, "error: resolve default config path: %v\n", err)
			return 1
		}
	}

	if !force {
		if _, err := os.Stat(targetPath); err == nil {
			fmt.Fprintf(stderr, "error: config file already exists at %s (pass --force to overwrite or --output - to preview)\n", targetPath)
			return 1
		}
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		fmt.Fprintf(stderr, "error: create config directory: %v\n", err)
		return 1
	}
	if err := os.WriteFile(targetPath, []byte(content), 0o600); err != nil {
		fmt.Fprintf(stderr, "error: write config file: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Wrote %s config to %s (mode 0600)\n", proto, targetPath)
	fmt.Fprintln(stdout, "\nNext steps:")
	fmt.Fprintf(stdout, "  1. Edit %s (or export LLM2ZETA_API_KEY) with your upstream endpoint and model.\n", targetPath)
	fmt.Fprintf(stdout, "  2. Validate and test one edit prediction: llm2zeta check --config %s --probe\n", targetPath)
	fmt.Fprintf(stdout, "  3. Install as background service:         llm2zeta service install --config %s\n", targetPath)
	fmt.Fprintf(stdout, "  4. Print Zed settings.json snippet:       llm2zeta zed-config --config %s\n", targetPath)
	return 0
}

func defaultProtocolURL(proto domain.Protocol) string {
	switch proto {
	case domain.ProtocolCompletions:
		return "http://127.0.0.1:11434/v1/completions"
	case domain.ProtocolMessages:
		return "https://api.example.com/v1/messages"
	case domain.ProtocolResponses:
		return "https://api.example.com/v1/responses"
	case domain.ProtocolChatCompletions:
		return "https://api.example.com/v1/chat/completions"
	default:
		return "https://api.example.com/v1/messages"
	}
}

func renderInitConfig(proto domain.Protocol, listenAddr, upstreamURL, model string) string {
	var b strings.Builder
	b.WriteString("# llm2zeta configuration (protocol: " + string(proto) + ")\n")
	b.WriteString("# Supports strict ${ENV_VAR} placeholder expansion so secrets can stay in environment variables.\n\n")
	b.WriteString("listen: " + yamlScalar(listenAddr) + "\n\n")
	b.WriteString("# Optional Bearer token required from Zed (recommended when exposing llm2zeta remotely).\n")
	b.WriteString("# inbound_api_key: ${LLM2ZETA_INBOUND_API_KEY}\n\n")
	b.WriteString("# Upstream wire protocol: completions | messages | responses | chat_completions\n")
	b.WriteString("protocol: " + string(proto) + "\n")
	b.WriteString("upstream_url: " + yamlScalar(upstreamURL) + "\n")
	b.WriteString("model: " + yamlScalar(model) + "\n")
	b.WriteString("force_model: true\n\n")

	switch proto {
	case domain.ProtocolCompletions:
		b.WriteString("# Leave api_key empty for unauthenticated local runtimes, or set auth_mode: bearer.\n")
		b.WriteString("# api_key: ${LLM2ZETA_API_KEY}\n")
		b.WriteString("auth_mode: none\n\n")
		b.WriteString("# Low-latency defaults for inline edit predictions\n")
		b.WriteString("max_tokens: 256\n")
	case domain.ProtocolMessages:
		b.WriteString("# auth_mode: auto sends x-api-key; use bearer if your endpoint expects Authorization: Bearer.\n")
		b.WriteString("api_key: ${LLM2ZETA_API_KEY}\n")
		b.WriteString("auth_mode: auto\n")
		b.WriteString("anthropic_version: \"2023-06-01\"\n\n")
		b.WriteString("# Low-latency defaults for inline edit predictions\n")
		b.WriteString("max_tokens: 256\n")
		b.WriteString("disable_thinking: true\n")
	case domain.ProtocolResponses:
		b.WriteString("# auth_mode: auto sends Authorization: Bearer.\n")
		b.WriteString("api_key: ${LLM2ZETA_API_KEY}\n")
		b.WriteString("auth_mode: auto\n\n")
		b.WriteString("# Low-latency defaults for inline edit predictions\n")
		b.WriteString("max_tokens: 256\n")
		b.WriteString("# reasoning_effort: minimal  # Optional for reasoning models (none | minimal | low)\n")
	case domain.ProtocolChatCompletions:
		b.WriteString("# auth_mode: auto sends Authorization: Bearer.\n")
		b.WriteString("api_key: ${LLM2ZETA_API_KEY}\n")
		b.WriteString("auth_mode: auto\n\n")
		b.WriteString("# Low-latency defaults for inline edit predictions\n")
		b.WriteString("max_tokens: 256\n")
		b.WriteString("# reasoning_effort: minimal  # Optional for reasoning models (none | minimal | low)\n")
	}

	b.WriteString("upstream_timeout: 15s\n")
	b.WriteString("max_concurrency: 8\n\n")
	b.WriteString("# Automatically defaults to true on loopback listen addresses, false when exposed remotely.\n")
	b.WriteString("# allow_private_upstream: true\n\n")
	b.WriteString("log_level: info\n")
	return b.String()
}

func defaultUserConfigPath(lookupEnv func(string) (string, bool)) (string, error) {
	if lookupEnv != nil {
		if xdg, ok := lookupEnv("XDG_CONFIG_HOME"); ok && strings.TrimSpace(xdg) != "" {
			return filepath.Join(strings.TrimSpace(xdg), "llm2zeta", "config.yaml"), nil
		}
		if home, ok := lookupEnv("HOME"); ok && strings.TrimSpace(home) != "" {
			return filepath.Join(strings.TrimSpace(home), ".config", "llm2zeta", "config.yaml"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "llm2zeta", "config.yaml"), nil
}

func discoverConfigForService(explicit string, lookupEnv func(string) (string, bool)) (string, bool, error) {
	if p := strings.TrimSpace(explicit); p != "" {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", false, err
		}
		info, err := os.Stat(abs)
		return abs, err == nil && !info.IsDir(), nil
	}
	if lookupEnv != nil {
		if v, ok := lookupEnv("LLM2ZETA_CONFIG"); ok && strings.TrimSpace(v) != "" {
			abs, err := filepath.Abs(strings.TrimSpace(v))
			if err != nil {
				return "", false, err
			}
			info, err := os.Stat(abs)
			return abs, err == nil && !info.IsDir(), nil
		}
	}

	var candidates []string
	for _, local := range []string{"llm2zeta.yaml", "llm2zeta.yml"} {
		if abs, err := filepath.Abs(local); err == nil {
			candidates = append(candidates, abs)
		}
	}
	defaultPath, err := defaultUserConfigPath(lookupEnv)
	if err != nil {
		return "", false, err
	}
	candidates = append(candidates, defaultPath)

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, true, nil
		}
	}
	return defaultPath, false, nil
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func yamlScalar(s string) string {
	if s == "" || strings.ContainsAny(s, " \t#\"'{}[],&*!|>%@`") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "?") {
		return strconv.Quote(s)
	}
	return s
}
