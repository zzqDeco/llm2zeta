package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDefaultBinaryPathPreservesSymlink(t *testing.T) {
	dir := t.TempDir()
	cellarBin := filepath.Join(dir, "Cellar", "llm2zeta", "0.2.0", "bin", "llm2zeta")
	if err := os.MkdirAll(filepath.Dir(cellarBin), 0o755); err != nil {
		t.Fatalf("mkdir cellar: %v", err)
	}
	if err := os.WriteFile(cellarBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write binary: %v", err)
	}

	symlinkBin := filepath.Join(dir, "bin", "llm2zeta")
	if err := os.MkdirAll(filepath.Dir(symlinkBin), 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	if err := os.Symlink(cellarBin, symlinkBin); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	otherBin := filepath.Join(dir, "bin", "other")
	if err := os.WriteFile(otherBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write other binary: %v", err)
	}

	// 1. Invoked via bare command name on PATH (e.g. Homebrew symlink) while
	// os.Executable returns resolved Cellar target (Linux /proc/self/exe behavior).
	got, err := resolveDefaultBinaryPath(
		"llm2zeta",
		func() (string, error) { return cellarBin, nil },
		func(name string) (string, error) {
			if name == "llm2zeta" {
				return symlinkBin, nil
			}
			return "", os.ErrNotExist
		},
	)
	if err != nil {
		t.Fatalf("resolve via PATH failed: %v", err)
	}
	if got != symlinkBin {
		t.Fatalf("expected symlink path %q, got %q", symlinkBin, got)
	}

	// 2. Invoked directly via symlink path.
	got, err = resolveDefaultBinaryPath(
		symlinkBin,
		func() (string, error) { return cellarBin, nil },
		nil,
	)
	if err != nil {
		t.Fatalf("resolve via explicit symlink failed: %v", err)
	}
	if got != symlinkBin {
		t.Fatalf("expected symlink path %q, got %q", symlinkBin, got)
	}

	// 3. Mismatched argv[0] falls back to os.Executable without EvalSymlinks.
	got, err = resolveDefaultBinaryPath(
		otherBin,
		func() (string, error) { return symlinkBin, nil },
		nil,
	)
	if err != nil {
		t.Fatalf("resolve fallback failed: %v", err)
	}
	if got != symlinkBin {
		t.Fatalf("expected executable symlink %q (not EvalSymlinks target), got %q", symlinkBin, got)
	}
}
