package domain

import "strings"

// CleanCompletionOutput normalizes upstream model output back into the exact
// string format Zed expects in RawCompletionResponse.choices[0].text.
func CleanCompletionOutput(raw string, mode PromptMode, wrapZeta1Markers bool) string {
	cleaned := stripThinkBlocks(raw)
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")

	if mode == PromptModeZeta1 {
		return cleanZeta1(cleaned, wrapZeta1Markers)
	}
	return stripOuterCodeFence(cleaned)
}

func cleanZeta1(text string, wrapMarkers bool) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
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
		inner = stripCursorMarkers(inner)
		if !wrapMarkers {
			return inner
		}
		return wrapEditableRegion(inner)
	}

	// No start marker present: strip outer markdown fence and any trailing end marker.
	inner := stripOuterCodeFence(text)
	if endIdx := strings.Index(inner, EditableRegionEndMarker); endIdx >= 0 {
		inner = inner[:endIdx]
		inner = strings.TrimSuffix(inner, "\n")
	}
	inner = stripCursorMarkers(inner)

	if !wrapMarkers {
		return inner
	}
	return wrapEditableRegion(inner)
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
