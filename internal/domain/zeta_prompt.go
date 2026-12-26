package domain

import "strings"

// Official Zeta1 markers matching zed-industries/zed crates/zeta_prompt/src/zeta_prompt.rs.
const (
	CursorMarker              = "<|user_cursor_is_here|>"
	UniversalCursorMarker     = "<|user_cursor|>"
	StartOfFileMarker         = "<|start_of_file|>"
	EditableRegionStartMarker = "<|editable_region_start|>"
	EditableRegionEndMarker   = "<|editable_region_end|>"

	zeta1InstructionHeader = "### Instruction:\n" +
		"You are a code completion assistant and your task is to analyze user edits and then rewrite an " +
		"excerpt that the user provides, suggesting the appropriate edits within the excerpt, taking " +
		"into account the cursor location.\n\n" +
		"### User Edits:\n\n"
	zeta1ExcerptHeader  = "\n\n### User Excerpt:\n\n"
	zeta1ResponseHeader = "\n\n### Response:\n"
)

// DefaultZeta1SystemPrompt instructs general-purpose instruction/chat LLMs to
// follow the Zeta editable-region rewrite contract without extraneous prose,
// markdown fences, unsolicited refactoring, or echoed outer context.
const DefaultZeta1SystemPrompt = `You are a code edit prediction engine. Analyze the user's recent edits and rewrite ONLY the code inside <|editable_region_start|> and <|editable_region_end|> to predict the next logical edit around <|user_cursor_is_here|>.

Strict rules:
1. Output ONLY the rewritten editable region wrapped between <|editable_region_start|> and <|editable_region_end|> (no markdown fences, no explanations).
2. Infer intent from ### User Edits: (e.g., propagate a recent rename, parameter update, or pattern) and complete/edit around <|user_cursor_is_here|>, removing <|user_cursor_is_here|> from your output.
3. Preserve every untouched line, comment, blank line, and indentation inside the editable region byte-for-byte. Do NOT reformat or refactor unrelated code.
4. Lines outside <|editable_region_start|> and <|editable_region_end|> in ### User Excerpt: are read-only context. NEVER copy them into your output.
5. If no change is needed, output the original editable region unchanged with <|user_cursor_is_here|> removed.

Example 1 (propagate edit and complete at cursor, excluding outer context):
### User Edits:
` + "```diff" + `
-func loadUser(id string) error {
+func loadUser(userID string) error {
` + "```" + `
### User Excerpt:
` + "```go" + `
package store
<|editable_region_start|>
func loadUser(userID string) error {
	if id == "" {
		return errors.New("empty")
	}
	return fetch(<|user_cursor_is_here|>)
}
<|editable_region_end|>
func closeStore() {}
` + "```" + `
Output:
<|editable_region_start|>
func loadUser(userID string) error {
	if userID == "" {
		return errors.New("empty")
	}
	return fetch(userID)
}
<|editable_region_end|>

Example 2 (already complete, no-op):
### User Excerpt:
` + "```go" + `
<|editable_region_start|>
func double(n int) int {
	return n * 2<|user_cursor_is_here|>
}
<|editable_region_end|>
` + "```" + `
Output:
<|editable_region_start|>
func double(n int) int {
	return n * 2
}
<|editable_region_end|>`

// DefaultRawCompletionSystemPrompt is the fallback instruction prompt when an
// inbound /v1/completions request is not in Zeta1 format (e.g. FIM or Zeta2).
const DefaultRawCompletionSystemPrompt = `You are a precise code completion engine. Continue directly from the end of the provided code prompt without repeating the prompt. Output ONLY the raw continuation text with no markdown code fences and no explanations.`

// Zeta1Parts holds parsed segments extracted from a Zed Zeta1 prompt.
type Zeta1Parts struct {
	UserEdits       string
	UserExcerpt     string
	EditableRegion  string
	ExcerptPrefix   string
	ExcerptSuffix   string
	ResponsePrefill string
}

// FormatZeta1Prompt constructs the canonical Zed Zeta1 completion prompt.
func FormatZeta1Prompt(inputEvents, inputExcerpt string) string {
	var b strings.Builder
	b.Grow(len(zeta1InstructionHeader) + len(inputEvents) + len(zeta1ExcerptHeader) + len(inputExcerpt) + len(zeta1ResponseHeader))
	b.WriteString(zeta1InstructionHeader)
	b.WriteString(inputEvents)
	b.WriteString(zeta1ExcerptHeader)
	b.WriteString(inputExcerpt)
	b.WriteString(zeta1ResponseHeader)
	return b.String()
}

// ParseZeta1Prompt detects and extracts Zeta1 prompt sections from a raw Zed
// /v1/completions prompt string.
func ParseZeta1Prompt(raw string) (Zeta1Parts, bool) {
	const editsMarker = "### User Edits:"
	const excerptMarker = "### User Excerpt:"
	const responseMarker = "### Response:"

	excerptIdx := findZeta1ExcerptHeader(raw, excerptMarker)
	if excerptIdx < 0 {
		// Fallback: accept raw excerpt directly if it contains Zeta1 editable markers.
		if strings.Contains(raw, EditableRegionStartMarker) && strings.Contains(raw, EditableRegionEndMarker) {
			trimmed := strings.TrimSpace(raw)
			prefix, editable, suffix := extractExcerptSegments(trimmed)
			return Zeta1Parts{
				UserExcerpt:    trimmed,
				EditableRegion: editable,
				ExcerptPrefix:  prefix,
				ExcerptSuffix:  suffix,
			}, true
		}
		return Zeta1Parts{}, false
	}

	var parts Zeta1Parts
	if editsIdx := findLineHeader(raw[:excerptIdx], editsMarker); editsIdx >= 0 {
		editsRaw := raw[editsIdx+len(editsMarker) : excerptIdx]
		parts.UserEdits = strings.TrimSpace(editsRaw)
	}

	afterExcerpt := raw[excerptIdx+len(excerptMarker):]
	if respIdx := findLastLineHeader(afterExcerpt, responseMarker); respIdx >= 0 {
		parts.UserExcerpt = strings.TrimSpace(afterExcerpt[:respIdx])
		parts.ResponsePrefill = strings.TrimLeft(afterExcerpt[respIdx+len(responseMarker):], "\r\n")
	} else {
		parts.UserExcerpt = strings.TrimSpace(afterExcerpt)
	}

	if parts.UserExcerpt == "" {
		return Zeta1Parts{}, false
	}
	parts.ExcerptPrefix, parts.EditableRegion, parts.ExcerptSuffix = extractExcerptSegments(parts.UserExcerpt)
	return parts, true
}

// findZeta1ExcerptHeader locates the true "### User Excerpt:" section boundary
// even when edited source files or diffs contain the literal string earlier.
func findZeta1ExcerptHeader(raw, marker string) int {
	// Scan line-anchored occurrences from the end backwards; prefer the last
	// occurrence whose remainder contains <|editable_region_start|>.
	bestAny := -1
	searchEnd := len(raw)
	for searchEnd > 0 {
		idx := strings.LastIndex(raw[:searchEnd], marker)
		if idx < 0 {
			break
		}
		atLineStart := idx == 0 || raw[idx-1] == '\n'
		after := idx + len(marker)
		atLineEnd := after == len(raw) || raw[after] == '\n' || raw[after] == '\r'
		if atLineStart && atLineEnd {
			if bestAny < 0 {
				bestAny = idx
			}
			if strings.Contains(raw[after:], EditableRegionStartMarker) {
				return idx
			}
		}
		searchEnd = idx
	}
	if bestAny >= 0 {
		return bestAny
	}
	return strings.Index(raw, marker)
}

func findLineHeader(s, marker string) int {
	offset := 0
	for offset < len(s) {
		idx := strings.Index(s[offset:], marker)
		if idx < 0 {
			return -1
		}
		pos := offset + idx
		atLineStart := pos == 0 || s[pos-1] == '\n'
		after := pos + len(marker)
		atLineEnd := after == len(s) || s[after] == '\n' || s[after] == '\r'
		if atLineStart && atLineEnd {
			return pos
		}
		offset = pos + len(marker)
	}
	return strings.Index(s, marker)
}

func findLastLineHeader(s, marker string) int {
	searchEnd := len(s)
	for searchEnd > 0 {
		idx := strings.LastIndex(s[:searchEnd], marker)
		if idx < 0 {
			return -1
		}
		atLineStart := idx == 0 || s[idx-1] == '\n'
		after := idx + len(marker)
		atLineEnd := after == len(s) || s[after] == '\n' || s[after] == '\r'
		if atLineStart && atLineEnd {
			return idx
		}
		searchEnd = idx
	}
	return -1
}

func extractExcerptSegments(excerpt string) (prefix, editableRegion, suffix string) {
	body := strings.ReplaceAll(excerpt, "\r\n", "\n")
	body = unwrapExcerptCodeFence(body)

	startIdx := strings.Index(body, EditableRegionStartMarker)
	if startIdx < 0 {
		return "", "", ""
	}

	rawPrefix := body[:startIdx]
	if sofIdx := strings.Index(rawPrefix, StartOfFileMarker); sofIdx >= 0 {
		afterSOF := rawPrefix[sofIdx+len(StartOfFileMarker):]
		afterSOF = strings.TrimPrefix(afterSOF, "\n")
		rawPrefix = rawPrefix[:sofIdx] + afterSOF
	}
	prefix = strings.TrimSuffix(rawPrefix, "\n")

	afterStart := startIdx + len(EditableRegionStartMarker)
	if afterStart < len(body) && body[afterStart] == '\n' {
		afterStart++
	}

	endIdx := strings.Index(body[afterStart:], EditableRegionEndMarker)
	if endIdx < 0 {
		return prefix, body[afterStart:], ""
	}

	editableRegion = strings.TrimSuffix(body[afterStart:afterStart+endIdx], "\n")
	rawSuffix := body[afterStart+endIdx+len(EditableRegionEndMarker):]
	rawSuffix = strings.TrimPrefix(rawSuffix, "\n")
	suffix = strings.TrimSuffix(rawSuffix, "\n")
	return prefix, editableRegion, suffix
}

func unwrapExcerptCodeFence(body string) string {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "```") {
		return body
	}
	nl := strings.IndexByte(trimmed, '\n')
	if nl < 0 {
		return body
	}
	inner := trimmed[nl+1:]
	if lastNL := strings.LastIndexByte(inner, '\n'); lastNL >= 0 {
		if strings.TrimSpace(inner[lastNL+1:]) == "```" {
			return inner[:lastNL]
		}
	} else if strings.TrimSpace(inner) == "```" {
		return ""
	}
	return inner
}

// RecommendedZeta1MaxTokens estimates a safe minimum max_tokens budget for
// rewriting editableRegion in full plus markers and predicted additions.
func RecommendedZeta1MaxTokens(editableRegion string) int {
	clean := stripCursorMarkers(strings.ReplaceAll(editableRegion, "\r\n", "\n"))
	if clean == "" {
		return 0
	}
	return len(clean)/3 + 160
}

// EnsureZeta1StopSequences returns a copy of stops containing
// EditableRegionEndMarker when space permits under the 4-stop wire limit.
func EnsureZeta1StopSequences(stops []string) []string {
	out := append([]string(nil), stops...)
	for _, s := range out {
		if s == EditableRegionEndMarker {
			return out
		}
	}
	if len(out) < 4 {
		out = append(out, EditableRegionEndMarker)
	}
	return out
}

// BuildInstructionPrompt converts an inbound /v1/completions prompt into a
// system + user instruction pair suitable for chat/messages/responses APIs.
func BuildInstructionPrompt(rawPrompt, customSystemPrompt string) (systemPrompt, userPrompt string, mode PromptMode, parts Zeta1Parts) {
	if parsed, ok := ParseZeta1Prompt(rawPrompt); ok {
		sys := strings.TrimSpace(customSystemPrompt)
		if sys == "" {
			sys = DefaultZeta1SystemPrompt
		}

		var b strings.Builder
		b.WriteString("### User Edits:\n\n")
		if parsed.UserEdits != "" {
			b.WriteString(parsed.UserEdits)
		} else {
			b.WriteString("(none)")
		}
		b.WriteString("\n\n### User Excerpt:\n\n")
		b.WriteString(parsed.UserExcerpt)
		b.WriteString("\n\nRewrite ONLY the lines inside <|editable_region_start|> and <|editable_region_end|>. Do not include read-only context lines outside those markers, markdown fences, or <|user_cursor_is_here|>.")
		return sys, b.String(), PromptModeZeta1, parsed
	}

	sys := strings.TrimSpace(customSystemPrompt)
	if sys == "" {
		sys = DefaultRawCompletionSystemPrompt
	}
	return sys, rawPrompt, PromptModeRaw, Zeta1Parts{}
}
