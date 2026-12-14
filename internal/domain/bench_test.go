package domain_test

import (
	"strings"
	"testing"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

func realisticZeta1Prompt() string {
	excerpt := "```internal/service/calc.go\npackage service\n\n" +
		strings.Repeat("\titem := computeValue(ctx, req.Items[i], cfg.Scale)\n", 70) +
		"<|editable_region_start|>\n" +
		"\ttotal := 0\n\tfor _, it := range req.Items {\n\t\ttotal += it.Weight<|user_cursor_is_here|>\n\t}\n\treturn total, nil\n" +
		"<|editable_region_end|>\n```"
	edits := "User edited internal/service/calc.go:\n```diff\n@@ -12,2 +12,4 @@\n+\ttotal := 0\n+\tfor _, it := range req.Items {\n```"
	return domain.FormatZeta1Prompt(edits, excerpt)
}

func BenchmarkBuildInstructionPromptZeta1(b *testing.B) {
	prompt := realisticZeta1Prompt()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, mode, _ := domain.BuildInstructionPrompt(prompt, "")
		if mode != domain.PromptModeZeta1 {
			b.Fatalf("expected zeta1 mode")
		}
	}
}

func BenchmarkCleanCompletionOutputZeta1(b *testing.B) {
	raw := "```go\n<|editable_region_start|>\n\ttotal := 0\n\tfor _, it := range req.Items {\n\t\ttotal += it.Weight * it.Factor\n\t}\n\treturn total, nil\n<|editable_region_end|>\n```"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := domain.CleanCompletionOutput(raw, domain.PromptModeZeta1, true)
		if out == "" {
			b.Fatalf("expected non-empty output")
		}
	}
}
