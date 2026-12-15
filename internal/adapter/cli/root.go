package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

// BuildVersion and BuildSHA are injected at link time via -ldflags.
var (
	BuildVersion = "dev"
	BuildSHA     = "dev"
)

// FlagValues captures parsed CLI flags without coupling to infra/config.
type FlagValues struct {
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
	Probe                bool
}

// RuntimeSummary holds safe, redacted configuration metadata for display.
type RuntimeSummary struct {
	ConfigFile           string
	ListenAddr           string
	Protocol             domain.Protocol
	EndpointHost         string
	EndpointPath         string
	Model                string
	ForceModel           bool
	HasUpstreamKey       bool
	HasInboundAuth       bool
	DisableThinking      bool
	ReasoningEffort      string
	MaxTokens            int
	UpstreamTimeout      time.Duration
	MaxConcurrency       int
	AllowPrivateUpstream bool
}

// ProbeOutput holds the result of a live opt-in upstream probe.
type ProbeOutput struct {
	Model            string
	Duration         time.Duration
	PromptTokens     int
	CompletionTokens int
	CacheReadTokens  int
	OutputPreview    string
}

// ServiceInstallOptions configures background service installation via Hooks.
type ServiceInstallOptions struct {
	OS         string
	BinaryPath string
	ConfigPath string
	Name       string
	DryRun     bool
}

// ServiceInstallResult reports the result of a service installation or dry-run.
type ServiceInstallResult struct {
	OS          string
	ServiceName string
	UnitPath    string
	LogPath     string
	BinaryPath  string
	ConfigPath  string
	Content     string
	DryRun      bool
}

// ServiceActionOptions selects an installed background service.
type ServiceActionOptions struct {
	OS   string
	Name string
}

// ServiceActionResult reports the service target affected by restart or uninstall.
type ServiceActionResult struct {
	OS          string
	ServiceName string
	UnitPath    string
	LogPath     string
}

// ServiceStatusResult reports installation and runtime state of the background service.
type ServiceStatusResult struct {
	OS          string
	ServiceName string
	UnitPath    string
	LogPath     string
	Installed   bool
	Running     bool
	Detail      string
}

// Hooks connects CLI commands to the composition root without importing infra.
type Hooks struct {
	Inspect          func(flags FlagValues) (RuntimeSummary, error)
	Serve            func(ctx context.Context, flags FlagValues) error
	Probe            func(ctx context.Context, flags FlagValues) (ProbeOutput, error)
	ServiceInstall   func(ctx context.Context, opts ServiceInstallOptions) (ServiceInstallResult, error)
	ServiceUninstall func(ctx context.Context, opts ServiceActionOptions) (ServiceActionResult, error)
	ServiceRestart   func(ctx context.Context, opts ServiceActionOptions) (ServiceActionResult, error)
	ServiceStatus    func(ctx context.Context, opts ServiceActionOptions) (ServiceStatusResult, error)
}

// Execute parses args and runs the selected subcommand.
func Execute(args []string, stdout, stderr io.Writer, hooks Hooks) int {
	sub := "serve"
	rest := args
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help", "-v", "--version", "version":
			sub = args[0]
			rest = args[1:]
		default:
			if !strings.HasPrefix(args[0], "-") {
				sub = args[0]
				rest = args[1:]
			}
		}
	}

	switch sub {
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "llm2zeta %s (%s)\n", BuildVersion, BuildSHA)
		return 0
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	case "init":
		return runInit(rest, stdout, stderr)
	case "service":
		return runService(rest, stdout, stderr, hooks)
	case "serve", "check", "zed-config":
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", sub)
		printUsage(stderr)
		return 2
	}

	fv, err := parseFlags(sub, rest, stderr)
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	switch sub {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := hooks.Serve(ctx, fv); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return 0

	case "check":
		summary, err := hooks.Inspect(fv)
		if err != nil {
			fmt.Fprintf(stderr, "config invalid: %v\n", err)
			return 1
		}
		printSummary(stdout, summary)
		if fv.Probe {
			fmt.Fprintln(stdout, "\nRunning live upstream probe (Zeta1 sample)...")
			ctx, cancel := context.WithTimeout(context.Background(), summary.UpstreamTimeout+5*time.Second)
			defer cancel()
			out, err := hooks.Probe(ctx, fv)
			if err != nil {
				fmt.Fprintf(stderr, "probe failed: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "Probe OK: model=%s latency=%s tokens=%d/%d cache_read=%d\n",
				out.Model, out.Duration.Round(time.Millisecond), out.PromptTokens, out.CompletionTokens, out.CacheReadTokens)
			fmt.Fprintf(stdout, "Cleaned output:\n%s\n", out.OutputPreview)
		}
		return 0

	case "zed-config":
		summary, err := hooks.Inspect(fv)
		if err != nil {
			fmt.Fprintf(stderr, "config invalid: %v\n", err)
			return 1
		}
		printZedConfig(stdout, summary)
		return 0
	}
	return 0
}

func parseFlags(cmd string, args []string, stderr io.Writer) (FlagValues, error) {
	fs := flag.NewFlagSet("llm2zeta "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		configFile       string
		listen           string
		inboundAPIKey    string
		protocol         string
		upstreamURL      string
		model            string
		forceModel       bool
		apiKey           string
		authMode         string
		anthropicVersion string
		systemPromptFile string
		maxTokens        int
		maxAllowedTokens int
		temperature      float64
		disableThinking  bool
		reasoningEffort  string
		upstreamTimeout  time.Duration
		maxConcurrency   int
		maxBodyBytes     int64
		drainGrace       time.Duration
		allowPrivate     bool
		logLevel         string
		environment      string
		pprofAddr        string
		probe            bool
	)

	fs.StringVar(&configFile, "config", "", "Path to YAML config file")
	fs.StringVar(&configFile, "c", "", "Path to YAML config file (shorthand)")
	fs.StringVar(&listen, "listen", "", "HTTP listen address (default 127.0.0.1:8787)")
	fs.StringVar(&inboundAPIKey, "inbound-api-key", "", "Optional Bearer API key required on /v1/completions")
	fs.StringVar(&protocol, "protocol", "", "Upstream protocol: completions | messages | responses | chat_completions")
	fs.StringVar(&upstreamURL, "upstream-url", "", "Upstream base URL or full endpoint URL")
	fs.StringVar(&model, "model", "", "Default upstream model identifier")
	fs.BoolVar(&forceModel, "force-model", true, "Always use configured --model even if Zed sends another model name")
	fs.StringVar(&apiKey, "api-key", "", "Upstream API key (prefer LLM2ZETA_API_KEY env var)")
	fs.StringVar(&authMode, "auth-mode", "", "Upstream auth header mode: auto | bearer | x-api-key | none")
	fs.StringVar(&anthropicVersion, "anthropic-version", "", "Anthropic version header for messages protocol")
	fs.StringVar(&systemPromptFile, "system-prompt-file", "", "Optional file overriding the instruction system prompt")
	fs.IntVar(&maxTokens, "max-tokens", 0, "Default max output tokens")
	fs.IntVar(&maxAllowedTokens, "max-allowed-tokens", 0, "Hard ceiling for max output tokens")
	fs.Float64Var(&temperature, "temperature", 0, "Default sampling temperature")
	fs.BoolVar(&disableThinking, "disable-thinking", true, "Disable extended thinking on messages protocol for low latency")
	fs.StringVar(&reasoningEffort, "reasoning-effort", "", "Optional reasoning effort (e.g. none, minimal, low) for responses/chat")
	fs.DurationVar(&upstreamTimeout, "timeout", 0, "Per-request upstream timeout (e.g. 15s)")
	fs.IntVar(&maxConcurrency, "max-concurrency", 0, "Maximum concurrent in-flight upstream requests")
	fs.Int64Var(&maxBodyBytes, "max-body-bytes", 0, "Maximum inbound request body size in bytes")
	fs.DurationVar(&drainGrace, "drain-grace", 0, "Grace period after /readyz flips to 503 on shutdown")
	fs.BoolVar(&allowPrivate, "allow-private-upstream", false, "Allow private/loopback upstream targets (default true for local bind)")
	fs.StringVar(&logLevel, "log-level", "", "Log level: debug | info | warn | error")
	fs.StringVar(&environment, "env", "", "Environment label in ECS logs (default local)")
	fs.StringVar(&pprofAddr, "pprof-addr", "", "Optional loopback-only pprof address (e.g. 127.0.0.1:6060)")
	if cmd == "check" {
		fs.BoolVar(&probe, "probe", false, "Send one live synthetic Zeta1 completion probe to upstream")
	}

	if err := fs.Parse(args); err != nil {
		return FlagValues{}, err
	}

	visited := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	fv := FlagValues{
		ConfigFile: configFile,
		Probe:      probe,
	}
	if visited["listen"] {
		fv.ListenAddr = &listen
	}
	if visited["inbound-api-key"] {
		fv.InboundAPIKey = &inboundAPIKey
	}
	if visited["protocol"] {
		fv.Protocol = &protocol
	}
	if visited["upstream-url"] {
		fv.UpstreamURL = &upstreamURL
	}
	if visited["model"] {
		fv.Model = &model
	}
	if visited["force-model"] {
		fv.ForceModel = &forceModel
	}
	if visited["api-key"] {
		fv.APIKey = &apiKey
	}
	if visited["auth-mode"] {
		fv.AuthMode = &authMode
	}
	if visited["anthropic-version"] {
		fv.AnthropicVersion = &anthropicVersion
	}
	if visited["system-prompt-file"] {
		fv.SystemPromptFile = &systemPromptFile
	}
	if visited["max-tokens"] {
		fv.DefaultMaxTokens = &maxTokens
	}
	if visited["max-allowed-tokens"] {
		fv.MaxAllowedTokens = &maxAllowedTokens
	}
	if visited["temperature"] {
		fv.Temperature = &temperature
	}
	if visited["disable-thinking"] {
		fv.DisableThinking = &disableThinking
	}
	if visited["reasoning-effort"] {
		fv.ReasoningEffort = &reasoningEffort
	}
	if visited["timeout"] {
		fv.UpstreamTimeout = &upstreamTimeout
	}
	if visited["max-concurrency"] {
		fv.MaxConcurrency = &maxConcurrency
	}
	if visited["max-body-bytes"] {
		fv.MaxBodyBytes = &maxBodyBytes
	}
	if visited["drain-grace"] {
		fv.DrainGrace = &drainGrace
	}
	if visited["allow-private-upstream"] {
		fv.AllowPrivateUpstream = &allowPrivate
	}
	if visited["log-level"] {
		fv.LogLevel = &logLevel
	}
	if visited["env"] {
		fv.Environment = &environment
	}
	if visited["pprof-addr"] {
		fv.PprofAddr = &pprofAddr
	}
	return fv, nil
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `llm2zeta - Zed Edit Prediction (Zeta) /v1/completions bridge

Usage:
  llm2zeta [serve] [flags]        Start the HTTP bridge server (default)
  llm2zeta init [flags]           Generate a protocol-specific YAML config file
  llm2zeta check [flags]          Validate configuration (--probe tests live upstream)
  llm2zeta zed-config [flags]     Print ready-to-paste Zed settings.json snippet
  llm2zeta service <action>       Manage macOS LaunchAgent / Linux systemd user service
  llm2zeta version                Print version and commit SHA

Quick start (by protocol: messages | responses | chat_completions | completions):
  llm2zeta init --protocol messages --upstream-url https://api.example.com/v1/messages --model your-model
  llm2zeta check --probe
  llm2zeta service install
  llm2zeta zed-config

Run 'llm2zeta <command> --help' for command flags and options.`)
}

func printSummary(w io.Writer, s RuntimeSummary) {
	fmt.Fprintln(w, "Configuration OK:")
	if s.ConfigFile != "" {
		fmt.Fprintf(w, "  config_file:            %s\n", s.ConfigFile)
	}
	fmt.Fprintf(w, "  listen:                 %s\n", s.ListenAddr)
	fmt.Fprintf(w, "  protocol:               %s\n", s.Protocol)
	fmt.Fprintf(w, "  upstream_target:        %s%s\n", s.EndpointHost, s.EndpointPath)
	fmt.Fprintf(w, "  model:                  %s (force_model=%v)\n", s.Model, s.ForceModel)
	fmt.Fprintf(w, "  upstream_api_key:       configured=%v\n", s.HasUpstreamKey)
	fmt.Fprintf(w, "  inbound_auth:           enabled=%v\n", s.HasInboundAuth)
	fmt.Fprintf(w, "  disable_thinking:       %v\n", s.DisableThinking)
	if s.ReasoningEffort != "" {
		fmt.Fprintf(w, "  reasoning_effort:       %s\n", s.ReasoningEffort)
	}
	fmt.Fprintf(w, "  max_tokens:             %d\n", s.MaxTokens)
	fmt.Fprintf(w, "  upstream_timeout:       %s\n", s.UpstreamTimeout)
	fmt.Fprintf(w, "  max_concurrency:        %d\n", s.MaxConcurrency)
	fmt.Fprintf(w, "  allow_private_upstream: %v\n", s.AllowPrivateUpstream)
}

func printZedConfig(w io.Writer, s RuntimeSummary) {
	clientURL := buildClientURL(s.ListenAddr)
	model := s.Model
	if model == "" {
		model = "zeta"
	}
	snippet := map[string]any{
		"edit_predictions": map[string]any{
			"mode":     "eager",
			"provider": "open_ai_compatible_api",
			"open_ai_compatible_api": map[string]any{
				"api_url":             clientURL,
				"model":               model,
				"prompt_format":       "zeta",
				"max_output_tokens":   256,
				"prediction_debounce": 200,
			},
		},
	}
	raw, _ := json.MarshalIndent(snippet, "", "  ")
	fmt.Fprintln(w, "Add the following to ~/.config/zed/settings.json:")
	fmt.Fprintln(w, string(raw))
	if s.HasInboundAuth {
		fmt.Fprintln(w, "\nInbound auth is enabled. Export before launching Zed (or store via Zed settings):")
		fmt.Fprintln(w, "  export ZED_OPEN_AI_COMPATIBLE_EDIT_PREDICTION_API_KEY=\"<your-inbound-api-key>\"")
	}
}

func buildClientURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "http://127.0.0.1:8787/v1/completions"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s/v1/completions", net.JoinHostPort(host, port))
}
