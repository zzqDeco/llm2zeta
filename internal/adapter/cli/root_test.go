package cli_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zzqDeco/llm2zeta/internal/adapter/cli"
	"github.com/zzqDeco/llm2zeta/internal/domain"
)

func TestInitAllProtocolsToStdout(t *testing.T) {
	protocols := []struct {
		proto      string
		wantURL    string
		wantMarker string
	}{
		{"messages", "https://api.example.com/v1/messages", "anthropic_version:"},
		{"responses", "https://api.example.com/v1/responses", "reasoning_effort:"},
		{"chat_completions", "https://api.example.com/v1/chat/completions", "reasoning_effort:"},
		{"completions", "http://127.0.0.1:11434/v1/completions", "auth_mode: none"},
	}

	for _, tc := range protocols {
		t.Run(tc.proto, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := cli.Execute([]string{"init", "--protocol", tc.proto, "--output", "-"}, &out, &errBuf, cli.Hooks{})
			if code != 0 {
				t.Fatalf("init %s failed (code=%d): %s", tc.proto, code, errBuf.String())
			}
			got := out.String()
			if !strings.Contains(got, "protocol: "+tc.proto) {
				t.Fatalf("expected protocol %s in output:\n%s", tc.proto, got)
			}
			if !strings.Contains(got, "upstream_url: "+tc.wantURL) {
				t.Fatalf("expected upstream_url %s in output:\n%s", tc.wantURL, got)
			}
			if !strings.Contains(got, tc.wantMarker) {
				t.Fatalf("expected marker %q in output:\n%s", tc.wantMarker, got)
			}
		})
	}
}

func TestInitFilePermissionsAndForceGuard(t *testing.T) {
	dir := t.TempDir()
	outFile := filepath.Join(dir, "sub", "config.yaml")

	var out, errBuf bytes.Buffer
	code := cli.Execute([]string{
		"init",
		"--protocol", "responses",
		"--upstream-url", "https://api.example.com",
		"--model", "fast-code-model",
		"--output", outFile,
	}, &out, &errBuf, cli.Hooks{})
	if code != 0 {
		t.Fatalf("init file failed (code=%d): %s", code, errBuf.String())
	}

	info, err := os.Stat(outFile)
	if err != nil {
		t.Fatalf("stat config file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(outFile)
	if !strings.Contains(string(raw), "model: fast-code-model") {
		t.Fatalf("unexpected generated file:\n%s", string(raw))
	}

	// Second call without --force must fail.
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"init", "--protocol", "messages", "--output", outFile}, &out, &errBuf, cli.Hooks{})
	if code == 0 {
		t.Fatal("expected init to refuse overwriting existing file without --force")
	}

	// Second call with --force succeeds and updates protocol.
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"init", "--protocol", "messages", "--output", outFile, "--force"}, &out, &errBuf, cli.Hooks{})
	if code != 0 {
		t.Fatalf("init --force failed (code=%d): %s", code, errBuf.String())
	}
	raw, _ = os.ReadFile(outFile)
	if !strings.Contains(string(raw), "protocol: messages") {
		t.Fatalf("expected overwritten messages config:\n%s", string(raw))
	}
}

func TestInitRejectsInvalidProtocol(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := cli.Execute([]string{"init", "--protocol", "unknown", "--output", "-"}, &out, &errBuf, cli.Hooks{})
	if code != 2 {
		t.Fatalf("expected exit code 2, got %d", code)
	}
}

func TestServiceSubcommands(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("protocol: messages\nupstream_url: https://api.example.com/v1/messages\n"), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	var gotInstallOpts cli.ServiceInstallOptions
	var inspected bool
	hooks := cli.Hooks{
		Inspect: func(flags cli.FlagValues) (cli.RuntimeSummary, error) {
			inspected = true
			if flags.ConfigFile != cfgPath {
				return cli.RuntimeSummary{}, errors.New("unexpected config file")
			}
			return cli.RuntimeSummary{
				ConfigFile: cfgPath,
				ListenAddr: "127.0.0.1:8787",
				Protocol:   domain.ProtocolMessages,
				Model:      "fast-model",
			}, nil
		},
		ServiceInstall: func(ctx context.Context, opts cli.ServiceInstallOptions) (cli.ServiceInstallResult, error) {
			gotInstallOpts = opts
			return cli.ServiceInstallResult{
				OS:          "darwin",
				ServiceName: "com.llm2zeta.agent",
				UnitPath:    "/tmp/com.llm2zeta.agent.plist",
				LogPath:     "/tmp/stderr.log",
				BinaryPath:  opts.BinaryPath,
				ConfigPath:  opts.ConfigPath,
				Content:     "<plist>ok</plist>\n",
				DryRun:      opts.DryRun,
			}, nil
		},
		ServiceStatus: func(ctx context.Context, opts cli.ServiceActionOptions) (cli.ServiceStatusResult, error) {
			return cli.ServiceStatusResult{
				OS:          "darwin",
				ServiceName: "com.llm2zeta.agent",
				UnitPath:    "/tmp/com.llm2zeta.agent.plist",
				LogPath:     "/tmp/stderr.log",
				Installed:   true,
				Running:     true,
				Detail:      "state = running, pid = 1234",
			}, nil
		},
		ServiceRestart: func(ctx context.Context, opts cli.ServiceActionOptions) (cli.ServiceActionResult, error) {
			return cli.ServiceActionResult{
				OS:          "darwin",
				ServiceName: "com.llm2zeta.agent",
				UnitPath:    "/tmp/com.llm2zeta.agent.plist",
				LogPath:     "/tmp/stderr.log",
			}, nil
		},
		ServiceUninstall: func(ctx context.Context, opts cli.ServiceActionOptions) (cli.ServiceActionResult, error) {
			return cli.ServiceActionResult{
				OS:          "darwin",
				ServiceName: "com.llm2zeta.agent",
				UnitPath:    "/tmp/com.llm2zeta.agent.plist",
			}, nil
		},
	}

	// Dry-run works even without inspecting or existing config.
	var out, errBuf bytes.Buffer
	code := cli.Execute([]string{"service", "install", "--dry-run", "--config", filepath.Join(dir, "missing.yaml"), "--binary", "/usr/local/bin/llm2zeta"}, &out, &errBuf, hooks)
	if code != 0 {
		t.Fatalf("dry-run install failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "<plist>ok</plist>") {
		t.Fatalf("expected dry-run rendered output, got:\n%s", out.String())
	}
	if inspected {
		t.Fatal("dry-run should not inspect missing config")
	}

	// Non-dry-run rejects missing config.
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"service", "install", "--config", filepath.Join(dir, "missing.yaml")}, &out, &errBuf, hooks)
	if code == 0 {
		t.Fatal("expected non-dry-run install to fail on missing config")
	}

	// Real install validates config and invokes hook.
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"service", "install", "--config", cfgPath, "--binary", "/usr/local/bin/llm2zeta"}, &out, &errBuf, hooks)
	if code != 0 {
		t.Fatalf("install failed: code=%d err=%s", code, errBuf.String())
	}
	if !inspected || gotInstallOpts.ConfigPath != cfgPath || gotInstallOpts.BinaryPath != "/usr/local/bin/llm2zeta" {
		t.Fatalf("unexpected install state: inspected=%v opts=%+v", inspected, gotInstallOpts)
	}
	if !strings.Contains(out.String(), "Installed and started com.llm2zeta.agent") {
		t.Fatalf("unexpected install output:\n%s", out.String())
	}

	// Status
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"service", "status"}, &out, &errBuf, hooks)
	if code != 0 || !strings.Contains(out.String(), "Running:   true") {
		t.Fatalf("unexpected status output (code=%d): %s %s", code, out.String(), errBuf.String())
	}

	// Restart
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"service", "restart"}, &out, &errBuf, hooks)
	if code != 0 || !strings.Contains(out.String(), "Restarted com.llm2zeta.agent") {
		t.Fatalf("unexpected restart output (code=%d): %s %s", code, out.String(), errBuf.String())
	}

	// Uninstall
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"service", "uninstall"}, &out, &errBuf, hooks)
	if code != 0 || !strings.Contains(out.String(), "Stopped and removed com.llm2zeta.agent") {
		t.Fatalf("unexpected uninstall output (code=%d): %s %s", code, out.String(), errBuf.String())
	}

	// Unknown action
	out.Reset()
	errBuf.Reset()
	code = cli.Execute([]string{"service", "bogus"}, &out, &errBuf, hooks)
	if code != 2 {
		t.Fatalf("expected exit code 2 for unknown service action, got %d", code)
	}
}

func TestTopLevelHelpAndVersionFlags(t *testing.T) {
	for _, flagArg := range []string{"--help", "-h", "help"} {
		var out, errBuf bytes.Buffer
		code := cli.Execute([]string{flagArg}, &out, &errBuf, cli.Hooks{})
		if code != 0 {
			t.Fatalf("%s returned exit %d: %s", flagArg, code, errBuf.String())
		}
		if !strings.Contains(out.String(), "llm2zeta init") || !strings.Contains(out.String(), "llm2zeta service") {
			t.Fatalf("%s did not print top-level usage:\n%s", flagArg, out.String())
		}
	}

	for _, flagArg := range []string{"--version", "-v", "version"} {
		var out, errBuf bytes.Buffer
		code := cli.Execute([]string{flagArg}, &out, &errBuf, cli.Hooks{})
		if code != 0 || !strings.HasPrefix(out.String(), "llm2zeta ") {
			t.Fatalf("%s returned code=%d out=%q err=%q", flagArg, code, out.String(), errBuf.String())
		}
	}
}
