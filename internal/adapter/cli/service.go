package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func runService(args []string, stdout, stderr io.Writer, hooks Hooks) int {
	if len(args) == 0 {
		printServiceUsage(stderr)
		return 2
	}

	action := args[0]
	rest := args[1:]

	switch action {
	case "help", "-h", "--help":
		printServiceUsage(stdout)
		return 0
	case "install":
		return runServiceInstall(rest, stdout, stderr, hooks)
	case "uninstall":
		return runServiceUninstall(rest, stdout, stderr, hooks)
	case "restart":
		return runServiceRestart(rest, stdout, stderr, hooks)
	case "status":
		return runServiceStatus(rest, stdout, stderr, hooks)
	default:
		fmt.Fprintf(stderr, "unknown service action %q\n\n", action)
		printServiceUsage(stderr)
		return 2
	}
}

func runServiceInstall(args []string, stdout, stderr io.Writer, hooks Hooks) int {
	fs := flag.NewFlagSet("llm2zeta service install", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		configPath string
		binaryPath string
		name       string
		targetOS   string
		dryRun     bool
	)

	fs.StringVar(&configPath, "config", "", "Path to YAML config file (auto-discovered if omitted)")
	fs.StringVar(&configPath, "c", "", "Path to YAML config file (shorthand)")
	fs.StringVar(&binaryPath, "binary", "", "Path to llm2zeta binary (defaults to current executable)")
	fs.StringVar(&name, "name", "", "Service label/unit name override")
	fs.StringVar(&targetOS, "os", "", "Target OS override for preview: darwin | linux")
	fs.BoolVar(&dryRun, "dry-run", false, "Print rendered service file without writing or activating it")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: llm2zeta service install [flags]")
		fmt.Fprintln(stderr, "\nInstalls and starts llm2zeta as a per-user background service (macOS LaunchAgent / Linux systemd --user).")
		fmt.Fprintln(stderr, "Flags:")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if hooks.ServiceInstall == nil {
		fmt.Fprintln(stderr, "error: service management is not configured")
		return 1
	}

	resolvedCfg, exists, err := discoverConfigForService(configPath, os.LookupEnv)
	if err != nil {
		fmt.Fprintf(stderr, "error: resolve config path: %v\n", err)
		return 1
	}
	if !dryRun {
		if !exists {
			fmt.Fprintf(stderr, "error: config file not found at %s (run 'llm2zeta init' first or pass --config)\n", resolvedCfg)
			return 1
		}
		if hooks.Inspect != nil {
			if _, err := hooks.Inspect(FlagValues{ConfigFile: resolvedCfg}); err != nil {
				fmt.Fprintf(stderr, "config invalid: %v\n", err)
				return 1
			}
		}
	}

	resolvedBin := strings.TrimSpace(binaryPath)
	if resolvedBin == "" {
		arg0 := ""
		if len(os.Args) > 0 {
			arg0 = os.Args[0]
		}
		exe, err := resolveDefaultBinaryPath(arg0, os.Executable, exec.LookPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: resolve current executable path: %v\n", err)
			return 1
		}
		resolvedBin = exe
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := hooks.ServiceInstall(ctx, ServiceInstallOptions{
		OS:         targetOS,
		BinaryPath: resolvedBin,
		ConfigPath: resolvedCfg,
		Name:       name,
		DryRun:     dryRun,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if res.DryRun {
		fmt.Fprintf(stdout, "# Target path: %s\n", res.UnitPath)
		fmt.Fprint(stdout, res.Content)
		return 0
	}

	fmt.Fprintf(stdout, "Installed and started %s (%s):\n", res.ServiceName, res.OS)
	fmt.Fprintf(stdout, "  unit:    %s\n", res.UnitPath)
	fmt.Fprintf(stdout, "  binary:  %s\n", res.BinaryPath)
	fmt.Fprintf(stdout, "  config:  %s\n", res.ConfigPath)
	fmt.Fprintf(stdout, "  logs:    %s\n", res.LogPath)
	fmt.Fprintln(stdout, "\nManage with:")
	fmt.Fprintln(stdout, "  llm2zeta service status")
	fmt.Fprintln(stdout, "  llm2zeta service restart")
	fmt.Fprintln(stdout, "  llm2zeta service uninstall")
	return 0
}

func runServiceUninstall(args []string, stdout, stderr io.Writer, hooks Hooks) int {
	opts, code, ok := parseServiceActionFlags("uninstall", args, stderr)
	if !ok {
		return code
	}
	if hooks.ServiceUninstall == nil {
		fmt.Fprintln(stderr, "error: service management is not configured")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res, err := hooks.ServiceUninstall(ctx, opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Stopped and removed %s (%s)\n", res.ServiceName, res.UnitPath)
	return 0
}

func runServiceRestart(args []string, stdout, stderr io.Writer, hooks Hooks) int {
	opts, code, ok := parseServiceActionFlags("restart", args, stderr)
	if !ok {
		return code
	}
	if hooks.ServiceRestart == nil {
		fmt.Fprintln(stderr, "error: service management is not configured")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res, err := hooks.ServiceRestart(ctx, opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Restarted %s (%s)\n", res.ServiceName, res.OS)
	fmt.Fprintf(stdout, "  logs: %s\n", res.LogPath)
	return 0
}

func runServiceStatus(args []string, stdout, stderr io.Writer, hooks Hooks) int {
	opts, code, ok := parseServiceActionFlags("status", args, stderr)
	if !ok {
		return code
	}
	if hooks.ServiceStatus == nil {
		fmt.Fprintln(stderr, "error: service management is not configured")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res, err := hooks.ServiceStatus(ctx, opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Service:   %s (%s)\n", res.ServiceName, res.OS)
	fmt.Fprintf(stdout, "Unit:      %s\n", res.UnitPath)
	fmt.Fprintf(stdout, "Installed: %v\n", res.Installed)
	fmt.Fprintf(stdout, "Running:   %v\n", res.Running)
	fmt.Fprintf(stdout, "Logs:      %s\n", res.LogPath)
	if res.Detail != "" {
		fmt.Fprintf(stdout, "Detail:    %s\n", res.Detail)
	}
	return 0
}

func parseServiceActionFlags(action string, args []string, stderr io.Writer) (ServiceActionOptions, int, bool) {
	fs := flag.NewFlagSet("llm2zeta service "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		name     string
		targetOS string
	)
	fs.StringVar(&name, "name", "", "Service label/unit name override")
	fs.StringVar(&targetOS, "os", "", "Target OS override: darwin | linux")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ServiceActionOptions{}, 0, false
		}
		return ServiceActionOptions{}, 2, false
	}
	return ServiceActionOptions{OS: targetOS, Name: name}, 0, true
}

func resolveDefaultBinaryPath(
	arg0 string,
	executable func() (string, error),
	lookPath func(string) (string, error),
) (string, error) {
	exe, err := executable()
	if err != nil {
		return "", err
	}
	absExe, err := filepath.Abs(exe)
	if err != nil {
		return "", err
	}
	absExe = filepath.Clean(absExe)

	// Prefer the invoked path (e.g. a stable Homebrew symlink such as
	// /opt/homebrew/bin/llm2zeta) without calling EvalSymlinks, so package
	// manager upgrades do not leave the service pointing at an old Cellar path.
	candidate := strings.TrimSpace(arg0)
	if candidate != "" {
		if !strings.ContainsRune(candidate, filepath.Separator) && lookPath != nil {
			if found, err := lookPath(candidate); err == nil {
				candidate = found
			} else {
				candidate = ""
			}
		}
		if candidate != "" {
			if absCand, err := filepath.Abs(candidate); err == nil {
				absCand = filepath.Clean(absCand)
				if sameExecutableFile(absCand, absExe) {
					return absCand, nil
				}
			}
		}
	}
	return absExe, nil
}

func sameExecutableFile(a, b string) bool {
	if a == b {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return false
	}
	return os.SameFile(infoA, infoB)
}

func printServiceUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage: llm2zeta service <action> [flags]

Manage llm2zeta as a per-user background daemon (macOS LaunchAgent / Linux systemd --user).

Actions:
  install    Render, install, and start the background service (--dry-run to preview)
  status     Show whether the background service is installed and running
  restart    Restart the background service after changing config or upgrading binary
  uninstall  Stop and remove the background service

Run 'llm2zeta service <action> --help' for action-specific flags.`)
}
