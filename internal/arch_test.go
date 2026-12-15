package internal_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCleanDDDArchitecture enforces Teamie-style 4-layer Hexagonal Clean DDD
// import boundaries via Go AST inspection.
func TestCleanDDDArchitecture(t *testing.T) {
	const modulePrefix = "github.com/zzqDeco/llm2zeta/internal"

	// 0. Root internal/ directory must contain zero non-test Go files.
	rootEntries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read root internal dir: %v", err)
	}
	for _, entry := range rootEntries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
			t.Errorf("forbidden flat non-test Go file in internal/: %s", entry.Name())
		}
	}

	checkDir := func(relDir string, checkImport func(file, imp string)) {
		entries, err := os.ReadDir(relDir)
		if err != nil {
			t.Fatalf("read dir %s: %v", relDir, err)
		}
		fset := token.NewFileSet()
		var goFiles int
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			goFiles++
			fullPath := filepath.Join(relDir, entry.Name())
			f, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}
			for _, imp := range f.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				checkImport(fullPath, impPath)
			}
		}
		if goFiles == 0 {
			t.Fatalf("expected non-test Go files in %s", relDir)
		}
	}

	// 1. domain must import Go standard library packages only.
	checkDir("domain", func(file, imp string) {
		if strings.Contains(imp, ".") || strings.HasPrefix(imp, "github.com/zzqDeco/llm2zeta/") {
			t.Errorf("domain layer violation in %s: forbidden non-stdlib import %q", file, imp)
		}
	})

	// 2. app must import Go standard library and internal/domain only.
	checkDir("app", func(file, imp string) {
		if imp == modulePrefix+"/domain" {
			return
		}
		if strings.Contains(imp, ".") || strings.HasPrefix(imp, "github.com/zzqDeco/llm2zeta/") {
			t.Errorf("app layer violation in %s: forbidden import %q (only stdlib and %s/domain allowed)", file, imp, modulePrefix)
		}
	})

	// 3. adapter/* must never import infra/* or root internal.
	for _, sub := range []string{"adapter/http", "adapter/cli"} {
		checkDir(sub, func(file, imp string) {
			if imp == modulePrefix || strings.HasPrefix(imp, modulePrefix+"/infra") {
				t.Errorf("adapter layer violation in %s: forbidden import %q", file, imp)
			}
		})
	}

	// 4. infra/* must never import app or adapter/*.
	for _, sub := range []string{"infra/config", "infra/observability", "infra/service", "infra/upstream"} {
		checkDir(sub, func(file, imp string) {
			if imp == modulePrefix || imp == modulePrefix+"/app" || strings.HasPrefix(imp, modulePrefix+"/adapter") {
				t.Errorf("infra layer violation in %s: forbidden import %q", file, imp)
			}
		})
	}
}
