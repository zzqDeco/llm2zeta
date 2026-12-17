package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultDarwinLabel          = "com.llm2zeta.agent"
	DefaultLinuxUnit            = "llm2zeta"
	defaultDarwinPollInterval   = 200 * time.Millisecond
	defaultDarwinUnloadTimeout  = 10 * time.Second
	defaultDarwinBootstrapTries = 4
)

var validServiceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// InstallOptions configures background user-service installation.
type InstallOptions struct {
	OS         string
	BinaryPath string
	ConfigPath string
	Name       string
	DryRun     bool
}

// InstallResult describes an installed (or rendered dry-run) user service.
type InstallResult struct {
	OS          string
	ServiceName string
	UnitPath    string
	LogPath     string
	BinaryPath  string
	ConfigPath  string
	Content     string
	DryRun      bool
}

// ActionOptions selects an installed background service for status/restart/uninstall.
type ActionOptions struct {
	OS   string
	Name string
}

// ActionResult describes the target affected by restart or uninstall.
type ActionResult struct {
	OS          string
	ServiceName string
	UnitPath    string
	LogPath     string
}

// StatusResult reports installation and live runtime state of the background service.
type StatusResult struct {
	OS          string
	ServiceName string
	UnitPath    string
	LogPath     string
	Installed   bool
	Running     bool
	Detail      string
}

// CommandRunner executes OS service manager commands (launchctl / systemctl).
type CommandRunner func(ctx context.Context, name string, args ...string) (string, error)

// Manager installs and controls per-user background services on macOS and Linux.
type Manager struct {
	goos          string
	lookupEnv     func(string) (string, bool)
	getuid        func() int
	run           CommandRunner
	pollInterval  time.Duration
	unloadTimeout time.Duration
}

// NewManager creates a Manager bound to the current host OS.
func NewManager() *Manager {
	return &Manager{
		goos:          runtime.GOOS,
		lookupEnv:     os.LookupEnv,
		getuid:        os.Getuid,
		run:           defaultCommandRunner,
		pollInterval:  defaultDarwinPollInterval,
		unloadTimeout: defaultDarwinUnloadTimeout,
	}
}

func defaultCommandRunner(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Install renders and (unless DryRun is true) installs and starts the user service.
func (m *Manager) Install(ctx context.Context, opts InstallOptions) (InstallResult, error) {
	targetOS, err := m.resolveOS(opts.OS)
	if err != nil {
		return InstallResult{}, err
	}

	binPath := strings.TrimSpace(opts.BinaryPath)
	if binPath == "" {
		return InstallResult{}, errors.New("binary path is required")
	}
	if err := validatePathValue("binary path", binPath); err != nil {
		return InstallResult{}, err
	}
	absBin, err := filepath.Abs(binPath)
	if err != nil {
		return InstallResult{}, fmt.Errorf("resolve binary path: %w", err)
	}

	cfgPath := strings.TrimSpace(opts.ConfigPath)
	if cfgPath == "" {
		return InstallResult{}, errors.New("config path is required")
	}
	if err := validatePathValue("config path", cfgPath); err != nil {
		return InstallResult{}, err
	}
	absCfg, err := filepath.Abs(cfgPath)
	if err != nil {
		return InstallResult{}, fmt.Errorf("resolve config path: %w", err)
	}

	home, err := m.homeDir()
	if err != nil {
		return InstallResult{}, err
	}

	name, err := resolveServiceName(targetOS, opts.Name)
	if err != nil {
		return InstallResult{}, err
	}

	switch targetOS {
	case "darwin":
		return m.installDarwin(ctx, home, name, absBin, absCfg, opts.DryRun)
	case "linux":
		return m.installLinux(ctx, home, name, absBin, absCfg, opts.DryRun)
	default:
		return InstallResult{}, fmt.Errorf("unsupported operating system %q (supported: darwin, linux)", targetOS)
	}
}

// Uninstall stops and removes the installed user service definition.
func (m *Manager) Uninstall(ctx context.Context, opts ActionOptions) (ActionResult, error) {
	targetOS, err := m.resolveOS(opts.OS)
	if err != nil {
		return ActionResult{}, err
	}
	home, err := m.homeDir()
	if err != nil {
		return ActionResult{}, err
	}
	name, err := resolveServiceName(targetOS, opts.Name)
	if err != nil {
		return ActionResult{}, err
	}

	switch targetOS {
	case "darwin":
		unitPath, _, stderrLog := darwinPaths(home, name)
		target := m.darwinTarget(name)
		_, _ = m.run(ctx, "launchctl", "bootout", target)
		if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ActionResult{}, fmt.Errorf("remove LaunchAgent plist: %w", err)
		}
		return ActionResult{
			OS:          targetOS,
			ServiceName: name,
			UnitPath:    unitPath,
			LogPath:     stderrLog,
		}, nil

	case "linux":
		unitFile := linuxUnitFile(name)
		unitPath := m.linuxUnitPath(home, unitFile)
		_, _ = m.run(ctx, "systemctl", "--user", "disable", "--now", unitFile)
		if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ActionResult{}, fmt.Errorf("remove systemd unit: %w", err)
		}
		_, _ = m.run(ctx, "systemctl", "--user", "daemon-reload")
		return ActionResult{
			OS:          targetOS,
			ServiceName: unitFile,
			UnitPath:    unitPath,
			LogPath:     "journalctl --user -u " + unitFile + " -f",
		}, nil

	default:
		return ActionResult{}, fmt.Errorf("unsupported operating system %q (supported: darwin, linux)", targetOS)
	}
}

// Restart restarts an already-installed background user service.
func (m *Manager) Restart(ctx context.Context, opts ActionOptions) (ActionResult, error) {
	targetOS, err := m.resolveOS(opts.OS)
	if err != nil {
		return ActionResult{}, err
	}
	home, err := m.homeDir()
	if err != nil {
		return ActionResult{}, err
	}
	name, err := resolveServiceName(targetOS, opts.Name)
	if err != nil {
		return ActionResult{}, err
	}

	switch targetOS {
	case "darwin":
		unitPath, _, stderrLog := darwinPaths(home, name)
		if _, err := os.Stat(unitPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ActionResult{}, fmt.Errorf("service %q is not installed (%s not found); run 'llm2zeta service install' first", name, unitPath)
			}
			return ActionResult{}, err
		}
		out, err := m.run(ctx, "launchctl", "kickstart", "-k", m.darwinTarget(name))
		if err != nil {
			return ActionResult{}, formatCmdErr("launchctl kickstart", out, err)
		}
		return ActionResult{
			OS:          targetOS,
			ServiceName: name,
			UnitPath:    unitPath,
			LogPath:     stderrLog,
		}, nil

	case "linux":
		unitFile := linuxUnitFile(name)
		unitPath := m.linuxUnitPath(home, unitFile)
		if _, err := os.Stat(unitPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ActionResult{}, fmt.Errorf("service %q is not installed (%s not found); run 'llm2zeta service install' first", unitFile, unitPath)
			}
			return ActionResult{}, err
		}
		out, err := m.run(ctx, "systemctl", "--user", "restart", unitFile)
		if err != nil {
			return ActionResult{}, formatCmdErr("systemctl --user restart", out, err)
		}
		return ActionResult{
			OS:          targetOS,
			ServiceName: unitFile,
			UnitPath:    unitPath,
			LogPath:     "journalctl --user -u " + unitFile + " -f",
		}, nil

	default:
		return ActionResult{}, fmt.Errorf("unsupported operating system %q (supported: darwin, linux)", targetOS)
	}
}

// Status inspects whether the user service is installed and currently active.
func (m *Manager) Status(ctx context.Context, opts ActionOptions) (StatusResult, error) {
	targetOS, err := m.resolveOS(opts.OS)
	if err != nil {
		return StatusResult{}, err
	}
	home, err := m.homeDir()
	if err != nil {
		return StatusResult{}, err
	}
	name, err := resolveServiceName(targetOS, opts.Name)
	if err != nil {
		return StatusResult{}, err
	}

	switch targetOS {
	case "darwin":
		unitPath, _, stderrLog := darwinPaths(home, name)
		_, statErr := os.Stat(unitPath)
		installed := statErr == nil
		res := StatusResult{
			OS:          targetOS,
			ServiceName: name,
			UnitPath:    unitPath,
			LogPath:     stderrLog,
			Installed:   installed,
		}
		out, err := m.run(ctx, "launchctl", "print", m.darwinTarget(name))
		if err != nil {
			if !installed {
				res.Detail = "not installed"
			} else {
				res.Detail = "installed but not loaded"
			}
			return res, nil
		}
		res.Running = strings.Contains(out, "state = running")
		res.Detail = summarizeLaunchctlPrint(out)
		return res, nil

	case "linux":
		unitFile := linuxUnitFile(name)
		unitPath := m.linuxUnitPath(home, unitFile)
		_, statErr := os.Stat(unitPath)
		installed := statErr == nil
		res := StatusResult{
			OS:          targetOS,
			ServiceName: unitFile,
			UnitPath:    unitPath,
			LogPath:     "journalctl --user -u " + unitFile + " -f",
			Installed:   installed,
		}
		activeOut, err := m.run(ctx, "systemctl", "--user", "is-active", unitFile)
		if err == nil && strings.TrimSpace(activeOut) == "active" {
			res.Running = true
		}
		detailOut, _ := m.run(ctx, "systemctl", "--user", "status", "--no-pager", "--lines=5", unitFile)
		if strings.TrimSpace(detailOut) != "" {
			res.Detail = strings.TrimSpace(detailOut)
		} else if !installed {
			res.Detail = "not installed"
		} else {
			res.Detail = strings.TrimSpace(activeOut)
		}
		return res, nil

	default:
		return StatusResult{}, fmt.Errorf("unsupported operating system %q (supported: darwin, linux)", targetOS)
	}
}

func (m *Manager) installDarwin(ctx context.Context, home, label, binPath, cfgPath string, dryRun bool) (InstallResult, error) {
	unitPath, stdoutLog, stderrLog := darwinPaths(home, label)
	content, err := renderDarwinPlist(label, binPath, cfgPath, home, stdoutLog, stderrLog)
	if err != nil {
		return InstallResult{}, err
	}
	res := InstallResult{
		OS:          "darwin",
		ServiceName: label,
		UnitPath:    unitPath,
		LogPath:     stderrLog,
		BinaryPath:  binPath,
		ConfigPath:  cfgPath,
		Content:     content,
		DryRun:      dryRun,
	}
	if dryRun {
		return res, nil
	}

	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create LaunchAgents directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(stderrLog), 0o700); err != nil {
		return InstallResult{}, fmt.Errorf("create log directory: %w", err)
	}
	if err := writeFileAtomic(unitPath, []byte(content), 0o644); err != nil {
		return InstallResult{}, fmt.Errorf("write LaunchAgent plist: %w", err)
	}

	domain := m.darwinDomain()
	target := m.darwinTarget(label)
	if _, err := m.run(ctx, "launchctl", "bootout", target); err == nil {
		// launchctl bootout tears down draining LaunchAgents asynchronously;
		// wait until the previous service disappears before bootstrapping.
		if err := m.waitForDarwinUnload(ctx, label, target); err != nil {
			return InstallResult{}, err
		}
	}
	_, _ = m.run(ctx, "launchctl", "enable", target)
	if err := m.bootstrapDarwin(ctx, domain, unitPath); err != nil {
		return InstallResult{}, err
	}
	if out, err := m.run(ctx, "launchctl", "kickstart", "-k", target); err != nil {
		return InstallResult{}, formatCmdErr("launchctl kickstart", out, err)
	}
	return res, nil
}

func (m *Manager) darwinPollInterval() time.Duration {
	if m.pollInterval > 0 {
		return m.pollInterval
	}
	return defaultDarwinPollInterval
}

func (m *Manager) darwinUnloadTimeout() time.Duration {
	if m.unloadTimeout > 0 {
		return m.unloadTimeout
	}
	return defaultDarwinUnloadTimeout
}

func (m *Manager) waitForDarwinUnload(ctx context.Context, label, target string) error {
	deadline := time.NewTimer(m.darwinUnloadTimeout())
	defer deadline.Stop()

	interval := m.darwinPollInterval()
	for {
		if _, err := m.run(ctx, "launchctl", "print", target); err != nil {
			return nil
		}
		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("waiting for existing LaunchAgent %q to unload: %w", label, ctx.Err())
		case <-deadline.C:
			wait.Stop()
			return fmt.Errorf("timed out waiting for existing LaunchAgent %q to unload", label)
		case <-wait.C:
		}
	}
}

func (m *Manager) bootstrapDarwin(ctx context.Context, domain, unitPath string) error {
	interval := m.darwinPollInterval()
	for attempt := 0; attempt < defaultDarwinBootstrapTries; attempt++ {
		out, err := m.run(ctx, "launchctl", "bootstrap", domain, unitPath)
		if err == nil {
			return nil
		}
		if attempt == defaultDarwinBootstrapTries-1 || !isTransientBootstrapErr(out, err) {
			return formatCmdErr("launchctl bootstrap", out, err)
		}
		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return formatCmdErr("launchctl bootstrap", out, ctx.Err())
		case <-wait.C:
		}
	}
	return nil
}

func isTransientBootstrapErr(output string, err error) bool {
	if err == nil {
		return false
	}
	combined := strings.ToLower(output + " " + err.Error())
	return strings.Contains(combined, "input/output error") || strings.Contains(combined, "exit status 5")
}

func (m *Manager) installLinux(ctx context.Context, home, name, binPath, cfgPath string, dryRun bool) (InstallResult, error) {
	unitFile := linuxUnitFile(name)
	unitPath := m.linuxUnitPath(home, unitFile)
	content := renderSystemdUnit(binPath, cfgPath)
	res := InstallResult{
		OS:          "linux",
		ServiceName: unitFile,
		UnitPath:    unitPath,
		LogPath:     "journalctl --user -u " + unitFile + " -f",
		BinaryPath:  binPath,
		ConfigPath:  cfgPath,
		Content:     content,
		DryRun:      dryRun,
	}
	if dryRun {
		return res, nil
	}

	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create systemd user directory: %w", err)
	}
	if err := writeFileAtomic(unitPath, []byte(content), 0o644); err != nil {
		return InstallResult{}, fmt.Errorf("write systemd unit: %w", err)
	}
	if out, err := m.run(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return InstallResult{}, formatCmdErr("systemctl --user daemon-reload", out, err)
	}
	if out, err := m.run(ctx, "systemctl", "--user", "enable", "--now", unitFile); err != nil {
		return InstallResult{}, formatCmdErr("systemctl --user enable --now", out, err)
	}
	return res, nil
}

func (m *Manager) resolveOS(override string) (string, error) {
	target := strings.ToLower(strings.TrimSpace(override))
	if target == "" {
		target = m.goos
	}
	switch target {
	case "darwin", "linux":
		return target, nil
	default:
		return "", fmt.Errorf("unsupported operating system %q (supported: darwin, linux)", target)
	}
}

func (m *Manager) homeDir() (string, error) {
	if m.lookupEnv != nil {
		if h, ok := m.lookupEnv("HOME"); ok && strings.TrimSpace(h) != "" {
			return strings.TrimSpace(h), nil
		}
	}
	return os.UserHomeDir()
}

func (m *Manager) darwinDomain() string {
	return "gui/" + strconv.Itoa(m.getuid())
}

func (m *Manager) darwinTarget(label string) string {
	return m.darwinDomain() + "/" + label
}

func darwinPaths(home, label string) (unitPath, stdoutLog, stderrLog string) {
	unitPath = filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	logDir := filepath.Join(home, "Library", "Logs", "llm2zeta")
	stdoutLog = filepath.Join(logDir, "stdout.log")
	stderrLog = filepath.Join(logDir, "stderr.log")
	return unitPath, stdoutLog, stderrLog
}

func (m *Manager) linuxUnitPath(home, unitFile string) string {
	if m.lookupEnv != nil {
		if xdg, ok := m.lookupEnv("XDG_CONFIG_HOME"); ok && strings.TrimSpace(xdg) != "" {
			return filepath.Join(strings.TrimSpace(xdg), "systemd", "user", unitFile)
		}
	}
	return filepath.Join(home, ".config", "systemd", "user", unitFile)
}

func linuxUnitFile(name string) string {
	if strings.HasSuffix(name, ".service") {
		return name
	}
	return name + ".service"
}

func resolveServiceName(targetOS, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		if targetOS == "darwin" {
			return DefaultDarwinLabel, nil
		}
		return DefaultLinuxUnit, nil
	}
	if !validServiceNameRe.MatchString(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid service name %q (allowed: [A-Za-z0-9._-], max 64 chars)", name)
	}
	return name, nil
}

func validatePathValue(field, val string) error {
	for _, r := range val {
		if r == '\n' || r == '\r' || r == 0 {
			return fmt.Errorf("%s must not contain control characters", field)
		}
	}
	return nil
}

func renderDarwinPlist(label, binPath, cfgPath, home, stdoutLog, stderrLog string) (string, error) {
	esc := func(s string) (string, error) {
		var buf bytes.Buffer
		if err := xml.EscapeText(&buf, []byte(s)); err != nil {
			return "", err
		}
		return buf.String(), nil
	}
	eLabel, err := esc(label)
	if err != nil {
		return "", err
	}
	eBin, err := esc(binPath)
	if err != nil {
		return "", err
	}
	eCfg, err := esc(cfgPath)
	if err != nil {
		return "", err
	}
	eHome, err := esc(home)
	if err != nil {
		return "", err
	}
	eStdout, err := esc(stdoutLog)
	if err != nil {
		return "", err
	}
	eStderr, err := esc(stderrLog)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>serve</string>
    <string>--config</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>ThrottleInterval</key>
  <integer>5</integer>
  <key>ProcessType</key>
  <string>Interactive</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>HOME</key>
    <string>%s</string>
  </dict>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, eLabel, eBin, eCfg, eHome, eStdout, eStderr), nil
}

func renderSystemdUnit(binPath, cfgPath string) string {
	return fmt.Sprintf(`[Unit]
Description=llm2zeta Zed Edit Prediction Bridge
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s serve --config %s
Restart=on-failure
RestartSec=2s
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=default.target
`, systemdQuote(binPath), systemdQuote(cfgPath))
}

func systemdQuote(arg string) string {
	if !strings.ContainsAny(arg, " \t\"'\\") {
		return arg
	}
	escaped := strings.ReplaceAll(arg, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".llm2zeta-service-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func summarizeLaunchctlPrint(out string) string {
	var stateLine, pidLine, exitLine string
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case stateLine == "" && strings.HasPrefix(trimmed, "state ="):
			stateLine = trimmed
		case pidLine == "" && strings.HasPrefix(trimmed, "pid ="):
			pidLine = trimmed
		case exitLine == "" && strings.HasPrefix(trimmed, "last exit code ="):
			exitLine = trimmed
		}
	}
	var kept []string
	for _, item := range []string{stateLine, pidLine, exitLine} {
		if item != "" {
			kept = append(kept, item)
		}
	}
	if len(kept) == 0 {
		return "loaded"
	}
	return strings.Join(kept, ", ")
}

func formatCmdErr(op, output string, err error) error {
	if output != "" {
		return fmt.Errorf("%s failed: %w (%s)", op, err, output)
	}
	return fmt.Errorf("%s failed: %w", op, err)
}
