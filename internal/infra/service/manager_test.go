package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDarwinInstallStatusRestartUninstall(t *testing.T) {
	home := t.TempDir()
	var cmds [][]string
	mgr := &Manager{
		goos: "darwin",
		lookupEnv: func(k string) (string, bool) {
			if k == "HOME" {
				return home, true
			}
			return "", false
		},
		getuid: func() int { return 501 },
		run: func(ctx context.Context, name string, args ...string) (string, error) {
			call := append([]string{name}, args...)
			cmds = append(cmds, call)
			if name == "launchctl" && len(args) > 0 && args[0] == "print" {
				return "\tstate = running\n\tpid = 4242\n\tlast exit code = 0\n\t\tstate = active\n\t\tstate = active\n", nil
			}
			return "", nil
		},
	}

	binPath := filepath.Join(home, ".local", "bin", "llm2zeta")
	cfgPath := filepath.Join(home, ".config", "llm2zeta", "config.yaml")

	// Dry-run does not touch disk or invoke launchctl.
	dry, err := mgr.Install(context.Background(), InstallOptions{
		BinaryPath: binPath,
		ConfigPath: cfgPath,
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dry-run install failed: %v", err)
	}
	if !dry.DryRun || len(cmds) != 0 {
		t.Fatalf("expected dry-run with zero commands, got dry=%v cmds=%v", dry.DryRun, cmds)
	}
	if _, err := os.Stat(dry.UnitPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run should not write plist: %v", err)
	}
	if !strings.Contains(dry.Content, "<string>Interactive</string>") {
		t.Fatalf("expected Interactive ProcessType in plist:\n%s", dry.Content)
	}

	// Real install writes plist, creates log dir, and calls launchctl sequence.
	res, err := mgr.Install(context.Background(), InstallOptions{
		BinaryPath: binPath,
		ConfigPath: cfgPath,
	})
	if err != nil {
		t.Fatalf("install failed: %v", err)
	}

	raw, err := os.ReadFile(res.UnitPath)
	if err != nil {
		t.Fatalf("read installed plist: %v", err)
	}
	if !strings.Contains(string(raw), binPath) || !strings.Contains(string(raw), cfgPath) {
		t.Fatalf("plist missing expected paths:\n%s", string(raw))
	}
	logInfo, err := os.Stat(filepath.Dir(res.LogPath))
	if err != nil {
		t.Fatalf("stat log dir: %v", err)
	}
	if logInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected log dir mode 0700, got %o", logInfo.Mode().Perm())
	}

	wantInstallCmds := [][]string{
		{"launchctl", "bootout", "gui/501/com.llm2zeta.agent"},
		{"launchctl", "enable", "gui/501/com.llm2zeta.agent"},
		{"launchctl", "bootstrap", "gui/501", res.UnitPath},
		{"launchctl", "kickstart", "-k", "gui/501/com.llm2zeta.agent"},
	}
	if !reflect.DeepEqual(cmds, wantInstallCmds) {
		t.Fatalf("unexpected launchctl install calls:\ngot:  %#v\nwant: %#v", cmds, wantInstallCmds)
	}

	// Status reports installed & running.
	st, err := mgr.Status(context.Background(), ActionOptions{})
	if err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if !st.Installed || !st.Running {
		t.Fatalf("expected installed & running, got %+v", st)
	}
	if st.Detail != "state = running, pid = 4242, last exit code = 0" {
		t.Fatalf("unexpected status detail: got %q", st.Detail)
	}

	// Restart triggers kickstart -k.
	cmds = nil
	if _, err := mgr.Restart(context.Background(), ActionOptions{}); err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	wantRestart := [][]string{{"launchctl", "kickstart", "-k", "gui/501/com.llm2zeta.agent"}}
	if !reflect.DeepEqual(cmds, wantRestart) {
		t.Fatalf("unexpected restart cmds: %#v", cmds)
	}

	// Uninstall boots out and deletes plist.
	cmds = nil
	if _, err := mgr.Uninstall(context.Background(), ActionOptions{}); err != nil {
		t.Fatalf("uninstall failed: %v", err)
	}
	if _, err := os.Stat(res.UnitPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected plist to be removed, stat err=%v", err)
	}
	wantUninstall := [][]string{{"launchctl", "bootout", "gui/501/com.llm2zeta.agent"}}
	if !reflect.DeepEqual(cmds, wantUninstall) {
		t.Fatalf("unexpected uninstall cmds: %#v", cmds)
	}
}

func TestLinuxInstallStatusRestartUninstall(t *testing.T) {
	home := t.TempDir()
	xdg := filepath.Join(home, "xdg-cfg")
	var cmds [][]string
	mgr := &Manager{
		goos: "linux",
		lookupEnv: func(k string) (string, bool) {
			switch k {
			case "HOME":
				return home, true
			case "XDG_CONFIG_HOME":
				return xdg, true
			}
			return "", false
		},
		getuid: func() int { return 1000 },
		run: func(ctx context.Context, name string, args ...string) (string, error) {
			cmds = append(cmds, append([]string{name}, args...))
			if name == "systemctl" && len(args) >= 2 && args[1] == "is-active" {
				return "active", nil
			}
			if name == "systemctl" && len(args) >= 2 && args[1] == "status" {
				return "● llm2zeta.service - active (running)", nil
			}
			return "", nil
		},
	}

	binPath := filepath.Join(home, "my bin", "llm2zeta")
	cfgPath := filepath.Join(home, "my config", "config.yaml")

	res, err := mgr.Install(context.Background(), InstallOptions{
		BinaryPath: binPath,
		ConfigPath: cfgPath,
	})
	if err != nil {
		t.Fatalf("linux install failed: %v", err)
	}
	wantUnitPath := filepath.Join(xdg, "systemd", "user", "llm2zeta.service")
	if res.UnitPath != wantUnitPath {
		t.Fatalf("expected unit path %q, got %q", wantUnitPath, res.UnitPath)
	}
	raw, err := os.ReadFile(res.UnitPath)
	if err != nil {
		t.Fatalf("read unit file: %v", err)
	}
	// Paths with spaces must be quoted for systemd ExecStart.
	if !strings.Contains(string(raw), `ExecStart="`+binPath+`" serve --config "`+cfgPath+`"`) {
		t.Fatalf("expected quoted ExecStart in systemd unit:\n%s", string(raw))
	}

	wantInstall := [][]string{
		{"systemctl", "--user", "daemon-reload"},
		{"systemctl", "--user", "enable", "--now", "llm2zeta.service"},
	}
	if !reflect.DeepEqual(cmds, wantInstall) {
		t.Fatalf("unexpected systemctl install cmds:\ngot:  %#v\nwant: %#v", cmds, wantInstall)
	}

	st, err := mgr.Status(context.Background(), ActionOptions{})
	if err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if !st.Installed || !st.Running {
		t.Fatalf("expected installed & running, got %+v", st)
	}

	cmds = nil
	if _, err := mgr.Restart(context.Background(), ActionOptions{}); err != nil {
		t.Fatalf("restart failed: %v", err)
	}
	wantRestart := [][]string{{"systemctl", "--user", "restart", "llm2zeta.service"}}
	if !reflect.DeepEqual(cmds, wantRestart) {
		t.Fatalf("unexpected restart cmds: %#v", cmds)
	}

	cmds = nil
	if _, err := mgr.Uninstall(context.Background(), ActionOptions{}); err != nil {
		t.Fatalf("uninstall failed: %v", err)
	}
	if _, err := os.Stat(res.UnitPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected unit file removed, stat err=%v", err)
	}
}

func TestValidationAndEscaping(t *testing.T) {
	home := filepath.Join(t.TempDir(), "user&name")
	mgr := &Manager{
		goos: "darwin",
		lookupEnv: func(k string) (string, bool) {
			if k == "HOME" {
				return home, true
			}
			return "", false
		},
		getuid: func() int { return 501 },
		run:    func(ctx context.Context, name string, args ...string) (string, error) { return "", nil },
	}

	// XML escaping in plist paths containing '&'
	dry, err := mgr.Install(context.Background(), InstallOptions{
		BinaryPath: filepath.Join(home, "bin", "llm2zeta"),
		ConfigPath: filepath.Join(home, "cfg", "config.yaml"),
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if !strings.Contains(dry.Content, "user&amp;name") {
		t.Fatalf("expected XML-escaped ampersand in plist:\n%s", dry.Content)
	}

	// Reject path traversal in service name
	if _, err := mgr.Install(context.Background(), InstallOptions{
		BinaryPath: "/usr/local/bin/llm2zeta",
		ConfigPath: "/tmp/config.yaml",
		Name:       "../evil",
		DryRun:     true,
	}); err == nil {
		t.Fatal("expected error for invalid service name")
	}

	// Reject unsupported OS
	if _, err := mgr.Install(context.Background(), InstallOptions{
		OS:         "windows",
		BinaryPath: "/usr/local/bin/llm2zeta",
		ConfigPath: "/tmp/config.yaml",
		DryRun:     true,
	}); err == nil {
		t.Fatal("expected error for unsupported OS")
	}

	// Reject newline in config path
	if _, err := mgr.Install(context.Background(), InstallOptions{
		BinaryPath: "/usr/local/bin/llm2zeta",
		ConfigPath: "/tmp/config\n.yaml",
		DryRun:     true,
	}); err == nil {
		t.Fatal("expected error for newline in path")
	}

	// Reject restart when not installed
	if _, err := mgr.Restart(context.Background(), ActionOptions{}); err == nil {
		t.Fatal("expected error restarting uninstalled service")
	}
}
