package domain_test

import (
	"net"
	"strings"
	"testing"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

func TestResolveEndpointURL(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		protocol domain.Protocol
		want     string
		wantErr  bool
	}{
		{
			name:     "openai base without version to responses",
			raw:      "https://api.openai.com",
			protocol: domain.ProtocolResponses,
			want:     "https://api.openai.com/v1/responses",
		},
		{
			name:     "openai v1 base to responses",
			raw:      "https://api.openai.com/v1/",
			protocol: domain.ProtocolResponses,
			want:     "https://api.openai.com/v1/responses",
		},
		{
			name:     "full responses endpoint preserved",
			raw:      "https://api.openai.com/v1/responses",
			protocol: domain.ProtocolResponses,
			want:     "https://api.openai.com/v1/responses",
		},
		{
			name:     "volcengine ark plan base to messages",
			raw:      "https://ark.cn-beijing.volces.com/api/plan",
			protocol: domain.ProtocolMessages,
			want:     "https://ark.cn-beijing.volces.com/api/plan/v1/messages",
		},
		{
			name:     "volcengine ark plan base to chat completions",
			raw:      "https://ark.cn-beijing.volces.com/api/plan/",
			protocol: domain.ProtocolChatCompletions,
			want:     "https://ark.cn-beijing.volces.com/api/plan/v1/chat/completions",
		},
		{
			name:     "volcengine v3 base to chat completions",
			raw:      "https://ark.cn-beijing.volces.com/api/v3",
			protocol: domain.ProtocolChatCompletions,
			want:     "https://ark.cn-beijing.volces.com/api/v3/chat/completions",
		},
		{
			name:     "ollama local completions",
			raw:      "http://127.0.0.1:11434/v1/completions",
			protocol: domain.ProtocolCompletions,
			want:     "http://127.0.0.1:11434/v1/completions",
		},
		{
			name:     "embedded userinfo rejected",
			raw:      "https://user:pass@api.openai.com/v1",
			protocol: domain.ProtocolResponses,
			wantErr:  true,
		},
		{
			name:     "non-http scheme rejected",
			raw:      "file:///etc/passwd",
			protocol: domain.ProtocolCompletions,
			wantErr:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.ResolveEndpointURL(tc.raw, tc.protocol)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (url=%q)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ResolveEndpointURL(%q, %q) = %q, want %q", tc.raw, tc.protocol, got, tc.want)
			}
		})
	}
}

func TestIsPublicIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"10.0.0.1", false},
		{"172.16.0.1", false},
		{"192.168.1.10", false},
		{"169.254.169.254", false},
		{"100.64.0.1", false},
		{"0.0.0.0", false},
		{"::1", false},
		{"fc00::1", false},
		{"fe80::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.0.0.5", false},
	}
	for _, tc := range cases {
		ip := net.ParseIP(tc.ip)
		if got := domain.IsPublicIP(ip); got != tc.want {
			t.Errorf("IsPublicIP(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestFormatAndParseZeta1Prompt(t *testing.T) {
	events := "User edited main.go:\n```diff\n@@ -1,2 +1,2 @@\n-func foo() {}\n+func add(a, b int) int {}\n```"
	excerpt := "```main.go\npackage main\n<|editable_region_start|>\nfunc add(a, b int) int {\n    <|user_cursor_is_here|>\n}\n<|editable_region_end|>\n```"

	formatted := domain.FormatZeta1Prompt(events, excerpt)
	if !strings.HasPrefix(formatted, "### Instruction:\n") || !strings.HasSuffix(formatted, "\n\n### Response:\n") {
		t.Fatalf("unexpected formatted prompt shape: %q", formatted)
	}

	parts, ok := domain.ParseZeta1Prompt(formatted)
	if !ok {
		t.Fatalf("expected ParseZeta1Prompt to succeed")
	}
	if parts.UserEdits != events {
		t.Fatalf("UserEdits mismatch:\ngot:  %q\nwant: %q", parts.UserEdits, events)
	}
	if parts.UserExcerpt != excerpt {
		t.Fatalf("UserExcerpt mismatch:\ngot:  %q\nwant: %q", parts.UserExcerpt, excerpt)
	}
	wantRegion := "func add(a, b int) int {\n    <|user_cursor_is_here|>\n}"
	if parts.EditableRegion != wantRegion {
		t.Fatalf("EditableRegion mismatch:\ngot:  %q\nwant: %q", parts.EditableRegion, wantRegion)
	}

	sys, user, mode, _ := domain.BuildInstructionPrompt(formatted, "")
	if mode != domain.PromptModeZeta1 {
		t.Fatalf("expected PromptModeZeta1, got %q", mode)
	}
	if !strings.Contains(sys, domain.EditableRegionStartMarker) {
		t.Fatalf("system prompt missing editable region instructions")
	}
	if !strings.Contains(user, events) || !strings.Contains(user, excerpt) {
		t.Fatalf("user prompt missing events or excerpt")
	}
}

func TestParseZeta1PromptWhenDiffContainsLiteralSectionHeaders(t *testing.T) {
	events := "User edited internal/domain/zeta_prompt.go:\n```diff\n+const excerptMarker = \"### User Excerpt:\"\n+### User Excerpt:\n```"
	excerpt := "```internal/domain/zeta_prompt.go\npackage domain\n<|editable_region_start|>\nfunc Parse() {\n\t<|user_cursor_is_here|>\n}\n<|editable_region_end|>\n```"
	formatted := domain.FormatZeta1Prompt(events, excerpt)

	parts, ok := domain.ParseZeta1Prompt(formatted)
	if !ok {
		t.Fatalf("expected ParseZeta1Prompt to succeed")
	}
	if parts.UserEdits != events {
		t.Fatalf("UserEdits split at wrong header:\ngot:  %q\nwant: %q", parts.UserEdits, events)
	}
	if parts.UserExcerpt != excerpt {
		t.Fatalf("UserExcerpt mismatch:\ngot:  %q\nwant: %q", parts.UserExcerpt, excerpt)
	}
}

func TestBuildInstructionPromptFallbackRaw(t *testing.T) {
	raw := "<|fim_prefix|>func add(a, b int) int {\n    return <|fim_suffix|>\n}<|fim_middle|>"
	sys, user, mode, _ := domain.BuildInstructionPrompt(raw, "")
	if mode != domain.PromptModeRaw {
		t.Fatalf("expected PromptModeRaw, got %q", mode)
	}
	if sys != domain.DefaultRawCompletionSystemPrompt {
		t.Fatalf("unexpected fallback system prompt: %q", sys)
	}
	if user != raw {
		t.Fatalf("expected raw prompt unchanged")
	}
}

func TestCleanCompletionOutput(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		mode  domain.PromptMode
		wrap  bool
		want  string
	}{
		{
			name: "zeta1 markers with markdown fence and prose",
			raw:  "Sure! Here is the code:\n```go\n<|editable_region_start|>\n    return a + b\n<|editable_region_end|>\n```\n",
			mode: domain.PromptModeZeta1,
			wrap: true,
			want: "<|editable_region_start|>\n    return a + b\n<|editable_region_end|>",
		},
		{
			name: "zeta1 strips think block and cursor marker while preserving indentation",
			raw:  "<think>considering return value</think>\n<|editable_region_start|>\n\treturn a + <|user_cursor_is_here|>b\n<|editable_region_end|>",
			mode: domain.PromptModeZeta1,
			wrap: true,
			want: "<|editable_region_start|>\n\treturn a + b\n<|editable_region_end|>",
		},
		{
			name: "zeta1 truncated by stop sequence without end marker",
			raw:  "<|editable_region_start|>\nfunc main() {\n    println(\"ok\")\n}\n",
			mode: domain.PromptModeZeta1,
			wrap: true,
			want: "<|editable_region_start|>\nfunc main() {\n    println(\"ok\")\n}\n<|editable_region_end|>",
		},
		{
			name: "zeta1 plain code inside markdown fence without markers",
			raw:  "```go\n    x := 1\n    return x\n```",
			mode: domain.PromptModeZeta1,
			wrap: true,
			want: "<|editable_region_start|>\n    x := 1\n    return x\n<|editable_region_end|>",
		},
		{
			name: "zeta1 markdown fence followed by trailing prose",
			raw:  "```go\n    return a + b\n```\nHope this helps!",
			mode: domain.PromptModeZeta1,
			wrap: true,
			want: "<|editable_region_start|>\n    return a + b\n<|editable_region_end|>",
		},
		{
			name: "zeta1 unwrapped output",
			raw:  "<|editable_region_start|>\n    return true\n<|editable_region_end|>",
			mode: domain.PromptModeZeta1,
			wrap: false,
			want: "    return true",
		},
		{
			name: "zeta1 explicit empty editable region",
			raw:  "<|editable_region_start|>\n<|editable_region_end|>",
			mode: domain.PromptModeZeta1,
			wrap: true,
			want: "<|editable_region_start|>\n<|editable_region_end|>",
		},
		{
			name: "raw mode strips fence and preserves indentation",
			raw:  "```python\n    return a + b\n```",
			mode: domain.PromptModeRaw,
			wrap: false,
			want: "    return a + b",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := domain.CleanCompletionOutput(tc.raw, tc.mode, tc.wrap)
			if got != tc.want {
				t.Fatalf("CleanCompletionOutput mismatch:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}

func TestParseZeta1PromptExtractsPrefixAndSuffix(t *testing.T) {
	excerpt := "```store.go\n<|start_of_file|>\npackage store\n\nfunc helper() {}\n<|editable_region_start|>\nfunc load(id string) error {\n\treturn fetch(<|user_cursor_is_here|>)\n}\n<|editable_region_end|>\nfunc closeStore() {}\n```"
	formatted := domain.FormatZeta1Prompt("", excerpt)

	parts, ok := domain.ParseZeta1Prompt(formatted)
	if !ok {
		t.Fatal("expected ParseZeta1Prompt to succeed")
	}
	wantPrefix := "package store\n\nfunc helper() {}"
	if parts.ExcerptPrefix != wantPrefix {
		t.Fatalf("ExcerptPrefix = %q, want %q", parts.ExcerptPrefix, wantPrefix)
	}
	wantEditable := "func load(id string) error {\n\treturn fetch(<|user_cursor_is_here|>)\n}"
	if parts.EditableRegion != wantEditable {
		t.Fatalf("EditableRegion = %q, want %q", parts.EditableRegion, wantEditable)
	}
	wantSuffix := "func closeStore() {}"
	if parts.ExcerptSuffix != wantSuffix {
		t.Fatalf("ExcerptSuffix = %q, want %q", parts.ExcerptSuffix, wantSuffix)
	}

	// Empty prefix and suffix should yield empty strings.
	minimal := domain.FormatZeta1Prompt("", "```a.go\n<|editable_region_start|>\nx := 1\n<|editable_region_end|>\n```")
	minParts, ok := domain.ParseZeta1Prompt(minimal)
	if !ok {
		t.Fatal("expected minimal ParseZeta1Prompt to succeed")
	}
	if minParts.ExcerptPrefix != "" || minParts.ExcerptSuffix != "" {
		t.Fatalf("expected empty prefix/suffix, got prefix=%q suffix=%q", minParts.ExcerptPrefix, minParts.ExcerptSuffix)
	}
}

func TestRecommendedZeta1MaxTokensAndStopSequences(t *testing.T) {
	if got := domain.RecommendedZeta1MaxTokens(""); got != 0 {
		t.Fatalf("empty region: got %d, want 0", got)
	}
	if got := domain.RecommendedZeta1MaxTokens("<|user_cursor_is_here|>"); got != 0 {
		t.Fatalf("cursor-only region: got %d, want 0", got)
	}
	small := strings.Repeat("a", 150)
	if got := domain.RecommendedZeta1MaxTokens(small); got != 210 {
		t.Fatalf("small region: got %d, want 210", got)
	}
	large := strings.Repeat("x", 1800)
	if got := domain.RecommendedZeta1MaxTokens(large); got != 760 {
		t.Fatalf("large region: got %d, want 760", got)
	}

	// Stop sequence auto-injection, deduplication, and 4-item wire cap.
	s1 := domain.EnsureZeta1StopSequences(nil)
	if len(s1) != 1 || s1[0] != domain.EditableRegionEndMarker {
		t.Fatalf("nil stops -> %v", s1)
	}
	s2 := domain.EnsureZeta1StopSequences([]string{domain.EditableRegionEndMarker, "END"})
	if len(s2) != 2 {
		t.Fatalf("existing stop should not be duplicated: %v", s2)
	}
	s3 := domain.EnsureZeta1StopSequences([]string{"A", "B", "C", "D"})
	if len(s3) != 4 {
		t.Fatalf("4-stop wire cap exceeded: %v", s3)
	}
}

func TestSanitizeZeta1OutputGuardrails(t *testing.T) {
	baseParts := domain.Zeta1Parts{
		UserExcerpt:    "```store.go\npackage store\nfunc helper() {}\n<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn <|user_cursor_is_here|>\n}\n<|editable_region_end|>\nfunc after() {}\n```",
		EditableRegion: "func target() {\n\tx := 1\n\treturn <|user_cursor_is_here|>\n}",
		ExcerptPrefix:  "package store\nfunc helper() {}",
		ExcerptSuffix:  "func after() {}",
	}
	wantOrig := "<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn \n}\n<|editable_region_end|>"

	t.Run("length truncation without end marker falls back to original region", func(t *testing.T) {
		raw := "<|editable_region_start|>\nfunc target() {\n\tx := 1"
		got := domain.SanitizeZeta1Output(raw, baseParts, "length", true)
		if got != wantOrig {
			t.Fatalf("got:\n%q\nwant:\n%q", got, wantOrig)
		}
	})

	t.Run("length finish WITH explicit end marker preserves completed edit", func(t *testing.T) {
		raw := "<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn x\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, baseParts, "length", true)
		if got != raw {
			t.Fatalf("got:\n%q\nwant:\n%q", got, raw)
		}
	})

	t.Run("stop finish without end marker preserves edit", func(t *testing.T) {
		raw := "<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn x\n}\n"
		want := "<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn x\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, baseParts, "stop", true)
		if got != want {
			t.Fatalf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("unmarked conversational refusal falls back to original region", func(t *testing.T) {
		raw := "Sorry, I cannot complete this code without more context."
		got := domain.SanitizeZeta1Output(raw, baseParts, "stop", true)
		if got != wantOrig {
			t.Fatalf("got:\n%q\nwant:\n%q", got, wantOrig)
		}
	})

	t.Run("unmarked valid raw code is preserved", func(t *testing.T) {
		raw := "func target() {\n\tx := 1\n\treturn x\n}"
		want := "<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn x\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, baseParts, "stop", true)
		if got != want {
			t.Fatalf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("echoed prefix and suffix lines are trimmed when anchored", func(t *testing.T) {
		raw := "<|editable_region_start|>\nfunc helper() {}\nfunc target() {\n\tx := 1\n\treturn x\n}\nfunc after() {}\n<|editable_region_end|>"
		want := "<|editable_region_start|>\nfunc target() {\n\tx := 1\n\treturn x\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, baseParts, "stop", true)
		if got != want {
			t.Fatalf("got:\n%q\nwant:\n%q", got, want)
		}
	})

	t.Run("repeated closing brace legitimately inside region is never stripped", func(t *testing.T) {
		braceParts := domain.Zeta1Parts{
			UserExcerpt:    "```a.go\nfunc outer() {\n}\n<|editable_region_start|>\n\tif ok {\n\t\treturn 1\n\t}\n}\n<|editable_region_end|>\n}\n```",
			EditableRegion: "\tif ok {\n\t\treturn 1\n\t}\n}",
			ExcerptPrefix:  "func outer() {\n}",
			ExcerptSuffix:  "}",
		}
		raw := "<|editable_region_start|>\n\tif ok {\n\t\treturn 2\n\t}\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, braceParts, "stop", true)
		if got != raw {
			t.Fatalf("falsely stripped legitimate brace:\ngot:  %q\nwant: %q", got, raw)
		}
	})

	t.Run("trailing whitespace jitter normalizes back to original", func(t *testing.T) {
		cleanParts := domain.Zeta1Parts{
			UserExcerpt:    "```a.go\n<|editable_region_start|>\nfunc double(n int) int {\n\treturn n * 2<|user_cursor_is_here|>\n}\n<|editable_region_end|>\n```",
			EditableRegion: "func double(n int) int {\n\treturn n * 2<|user_cursor_is_here|>\n}",
		}
		raw := "<|editable_region_start|>\nfunc double(n int) int {   \n\treturn n * 2\t\n}\n<|editable_region_end|>"
		want := "<|editable_region_start|>\nfunc double(n int) int {\n\treturn n * 2\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, cleanParts, "stop", true)
		if got != want {
			t.Fatalf("trailing whitespace jitter not normalized:\ngot:  %q\nwant: %q", got, want)
		}
	})

	t.Run("boundary blank-line jitter normalizes back to original", func(t *testing.T) {
		cleanParts := domain.Zeta1Parts{
			UserExcerpt:    "```a.go\n<|editable_region_start|>\nfunc double(n int) int {\n\treturn n * 2<|user_cursor_is_here|>\n}\n<|editable_region_end|>\n```",
			EditableRegion: "func double(n int) int {\n\treturn n * 2<|user_cursor_is_here|>\n}",
		}
		raw := "<|editable_region_start|>\n\nfunc double(n int) int {\n\treturn n * 2\n}\n\n<|editable_region_end|>"
		want := "<|editable_region_start|>\nfunc double(n int) int {\n\treturn n * 2\n}\n<|editable_region_end|>"
		got := domain.SanitizeZeta1Output(raw, cleanParts, "stop", true)
		if got != want {
			t.Fatalf("boundary blank-line jitter not normalized:\ngot:  %q\nwant: %q", got, want)
		}
	})
}
