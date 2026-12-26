package domain

import "strings"

// CleanCompletionOutput normalizes upstream model output back into the exact
// string format Zed expects in RawCompletionResponse.choices[0].text.
func CleanCompletionOutput(raw string, mode PromptMode, wrapZeta1Markers bool) string {
	if mode == PromptModeZeta1 {
		return SanitizeZeta1Output(raw, Zeta1Parts{}, "", wrapZeta1Markers)
	}
	cleaned := stripThinkBlocks(raw)
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	return stripOuterCodeFence(cleaned)
}

// SanitizeZeta1Output normalizes a Zeta1 completion using the original prompt
// segments and upstream finish reason to guard against mid-block truncation,
// unmarked conversational refusals, echoed outer excerpt lines, and spurious
// whitespace-only jitter.
func SanitizeZeta1Output(raw string, parts Zeta1Parts, finishReason string, wrapMarkers bool) string {
	cleaned := stripThinkBlocks(raw)
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")

	hasOrig := parts.EditableRegion != "" || strings.Contains(parts.UserExcerpt, EditableRegionStartMarker)
	origClean := stripCursorMarkers(strings.ReplaceAll(parts.EditableRegion, "\r\n", "\n"))

	// Guardrail 1: If the model hit max_tokens without closing the editable
	// region, degrade cleanly to the original region rather than returning a
	// truncated half-block that deletes trailing code in Zed.
	if hasOrig && strings.EqualFold(strings.TrimSpace(finishReason), "length") && !strings.Contains(cleaned, EditableRegionEndMarker) {
		return formatZeta1Output(origClean, wrapMarkers)
	}

	if strings.TrimSpace(cleaned) == "" {
		return ""
	}

	// Guardrail 2: Intercept unmarked conversational refusal/meta prose when
	// the model emitted neither Zeta1 markers nor a markdown code fence.
	if hasOrig &&
		!strings.Contains(cleaned, EditableRegionStartMarker) &&
		!strings.Contains(cleaned, EditableRegionEndMarker) &&
		!strings.HasPrefix(strings.TrimLeft(cleaned, " \t\n"), "```") &&
		isConversationalProse(cleaned, origClean) {
		return formatZeta1Output(origClean, wrapMarkers)
	}

	inner := extractZeta1Inner(cleaned)
	if hasOrig {
		// Guardrail 3: Trim read-only excerpt prefix/suffix lines accidentally
		// echoed inside the editable region (strictly anchor-checked).
		inner = trimEchoedExcerptBoundaries(inner, origClean, parts.ExcerptPrefix, parts.ExcerptSuffix)
		// Guardrail 4: Normalize spurious trailing-whitespace or boundary
		// blank-line jitter back to origClean so Zed does not show noise diffs.
		inner = normalizeSpuriousWhitespaceJitter(inner, origClean)
	}

	return formatZeta1Output(inner, wrapMarkers)
}

func formatZeta1Output(inner string, wrapMarkers bool) string {
	if !wrapMarkers {
		return inner
	}
	return wrapEditableRegion(inner)
}

func extractZeta1Inner(text string) string {
	// If the model emitted explicit Zeta1 markers (even with surrounding prose
	// or code fences), slice out the exact editable region first.
	if startIdx := strings.Index(text, EditableRegionStartMarker); startIdx >= 0 {
		innerStart := startIdx + len(EditableRegionStartMarker)
		if innerStart < len(text) && text[innerStart] == '\n' {
			innerStart++
		}
		inner := text[innerStart:]
		if endIdx := strings.Index(inner, EditableRegionEndMarker); endIdx >= 0 {
			inner = inner[:endIdx]
			inner = strings.TrimSuffix(inner, "\n")
		} else {
			// Stop sequence may have truncated the closing marker; also trim a
			// trailing closing markdown fence and the single newline that
			// immediately preceded <|editable_region_end|>.
			inner = trimTrailingFenceLine(inner)
			inner = strings.TrimSuffix(inner, "\n")
		}
		return stripCursorMarkers(inner)
	}

	// No start marker present: strip outer markdown fence and any trailing end marker.
	inner := stripOuterCodeFence(text)
	if endIdx := strings.Index(inner, EditableRegionEndMarker); endIdx >= 0 {
		inner = inner[:endIdx]
		inner = strings.TrimSuffix(inner, "\n")
	}
	return stripCursorMarkers(inner)
}

var conversationalProsePrefixes = []string{
	"i cannot ",
	"i can't ",
	"i am unable ",
	"i'm unable ",
	"sorry,",
	"sorry ",
	"i apologize",
	"no changes ",
	"there are no changes",
	"no edit ",
	"nothing to change",
}

func isConversationalProse(cleaned, origClean string) bool {
	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return false
	}
	firstLine := trimmed
	if nl := strings.IndexByte(firstLine, '\n'); nl >= 0 {
		firstLine = firstLine[:nl]
	}
	lower := strings.ToLower(strings.TrimSpace(firstLine))
	matched := false
	for _, p := range conversationalProsePrefixes {
		if strings.HasPrefix(lower, p) {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	if origClean == "" {
		return true
	}

	origSet := make(map[string]struct{})
	for _, line := range strings.Split(origClean, "\n") {
		t := strings.TrimSpace(line)
		if len(t) >= 3 {
			origSet[t] = struct{}{}
		}
	}
	for _, line := range strings.Split(cleaned, "\n") {
		t := strings.TrimSpace(line)
		if len(t) >= 3 {
			if _, ok := origSet[t]; ok {
				return false
			}
		}
	}
	return true
}

func trimEchoedExcerptBoundaries(inner, origClean, excerptPrefix, excerptSuffix string) string {
	if origClean == "" {
		return inner
	}
	origLines := strings.Split(origClean, "\n")
	outLines := strings.Split(inner, "\n")

	if excerptPrefix != "" && len(outLines) > 1 {
		preLines := strings.Split(excerptPrefix, "\n")
		maxK := min(5, len(preLines), len(outLines)-1)
		for k := maxK; k >= 1; k-- {
			echo := preLines[len(preLines)-k:]
			if slicesEqual(outLines[:k], echo) &&
				!(len(origLines) >= k && slicesEqual(origLines[:k], echo)) &&
				outLines[k] == origLines[0] {
				outLines = outLines[k:]
				break
			}
		}
	}

	if excerptSuffix != "" && len(outLines) > 1 {
		sufLines := strings.Split(excerptSuffix, "\n")
		maxK := min(5, len(sufLines), len(outLines)-1)
		for k := maxK; k >= 1; k-- {
			echo := sufLines[:k]
			if slicesEqual(outLines[len(outLines)-k:], echo) &&
				!(len(origLines) >= k && slicesEqual(origLines[len(origLines)-k:], echo)) &&
				outLines[len(outLines)-k-1] == origLines[len(origLines)-1] {
				outLines = outLines[:len(outLines)-k]
				break
			}
		}
	}

	return strings.Join(outLines, "\n")
}

func normalizeSpuriousWhitespaceJitter(inner, origClean string) string {
	if inner == origClean {
		return origClean
	}
	if stripLineTrailingHorizontalSpace(inner) == stripLineTrailingHorizontalSpace(origClean) {
		return origClean
	}
	if strings.Trim(inner, "\n") != "" && strings.Trim(inner, "\n") == strings.Trim(origClean, "\n") {
		return origClean
	}
	return inner
}

func stripLineTrailingHorizontalSpace(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.Join(lines, "\n")
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func wrapEditableRegion(inner string) string {
	if inner == "" {
		return EditableRegionStartMarker + "\n" + EditableRegionEndMarker
	}
	return EditableRegionStartMarker + "\n" + inner + "\n" + EditableRegionEndMarker
}

func stripCursorMarkers(s string) string {
	s = strings.ReplaceAll(s, CursorMarker, "")
	s = strings.ReplaceAll(s, UniversalCursorMarker, "")
	return s
}

// stripThinkBlocks removes leaked <think>...</think> reasoning tags emitted by
// some OpenAI-compatible gateways even when thinking is disabled.
func stripThinkBlocks(s string) string {
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(s[start+len("<think>"):], "</think>")
		if end < 0 {
			s = s[:start]
			break
		}
		after := start + len("<think>") + end + len("</think>")
		s = s[:start] + strings.TrimLeft(s[after:], "\r\n")
	}
	return s
}

// stripOuterCodeFence strips a single wrapping markdown code fence (including
// any trailing prose after the closing fence line) while preserving leading
// indentation of the code inside.
func stripOuterCodeFence(s string) string {
	trimmedLead := strings.TrimLeft(s, " \t\r\n")
	if !strings.HasPrefix(trimmedLead, "```") {
		return s
	}
	nl := strings.IndexByte(trimmedLead, '\n')
	if nl < 0 {
		return s
	}
	body := trimmedLead[nl+1:]

	// Find a closing fence line ("```") even if the model added trailing prose after it.
	if endIdx := findClosingFenceLine(body); endIdx >= 0 {
		return body[:endIdx]
	}
	return trimTrailingFenceLine(body)
}

func findClosingFenceLine(body string) int {
	offset := 0
	for offset <= len(body) {
		nl := strings.IndexByte(body[offset:], '\n')
		var line string
		var next int
		if nl < 0 {
			line = body[offset:]
			next = len(body) + 1
		} else {
			line = body[offset : offset+nl]
			next = offset + nl + 1
		}
		if strings.TrimSpace(line) == "```" {
			if offset == 0 {
				return 0
			}
			return offset - 1
		}
		offset = next
	}
	return -1
}

func trimTrailingFenceLine(s string) string {
	trimmedRight := strings.TrimRight(s, " \t\r\n")
	if !strings.HasSuffix(trimmedRight, "```") {
		return s
	}
	lastNL := strings.LastIndexByte(trimmedRight, '\n')
	if lastNL < 0 {
		if strings.TrimSpace(trimmedRight) == "```" {
			return ""
		}
		return s
	}
	if strings.TrimSpace(trimmedRight[lastNL+1:]) == "```" {
		return trimmedRight[:lastNL]
	}
	return s
}
