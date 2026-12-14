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
