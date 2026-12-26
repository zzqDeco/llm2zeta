package llm2zeta

import "github.com/zzqDeco/llm2zeta/internal/domain"

// Zeta1 markers matching Zed's zeta_prompt crate.
const (
	CursorMarker              = domain.CursorMarker
	StartOfFileMarker         = domain.StartOfFileMarker
	EditableRegionStartMarker = domain.EditableRegionStartMarker
	EditableRegionEndMarker   = domain.EditableRegionEndMarker
)

// Zeta1Parts holds parsed segments from a Zeta1 completion prompt.
type Zeta1Parts struct {
	UserEdits       string
	UserExcerpt     string
	EditableRegion  string
	ExcerptPrefix   string
	ExcerptSuffix   string
	ResponsePrefill string
}

// FormatZeta1Prompt builds a canonical Zed Zeta1 completion prompt from user
// edits and an excerpt marked with <|editable_region_start|> /
// <|user_cursor_is_here|> / <|editable_region_end|>.
func FormatZeta1Prompt(inputEvents, inputExcerpt string) string {
	return domain.FormatZeta1Prompt(inputEvents, inputExcerpt)
}

// ParseZeta1Prompt parses a raw Zeta1 completion prompt into structured parts.
func ParseZeta1Prompt(raw string) (Zeta1Parts, bool) {
	p, ok := domain.ParseZeta1Prompt(raw)
	if !ok {
		return Zeta1Parts{}, false
	}
	return Zeta1Parts{
		UserEdits:       p.UserEdits,
		UserExcerpt:     p.UserExcerpt,
		EditableRegion:  p.EditableRegion,
		ExcerptPrefix:   p.ExcerptPrefix,
		ExcerptSuffix:   p.ExcerptSuffix,
		ResponsePrefill: p.ResponsePrefill,
	}, true
}

// CleanZeta1Output strips thinking tags, markdown fences, and cursor markers
// from an LLM response and returns a clean Zeta1 editable region string.
func CleanZeta1Output(raw string, wrapMarkers bool) string {
	return domain.CleanCompletionOutput(raw, domain.PromptModeZeta1, wrapMarkers)
}

// SanitizeZeta1Output cleans a Zeta1 model response using parsed prompt
// boundaries and finishReason to guard against truncation, conversational
// refusals, echoed outer context lines, and spurious whitespace jitter.
func SanitizeZeta1Output(raw string, parts Zeta1Parts, finishReason string, wrapMarkers bool) string {
	return domain.SanitizeZeta1Output(raw, domain.Zeta1Parts{
		UserEdits:       parts.UserEdits,
		UserExcerpt:     parts.UserExcerpt,
		EditableRegion:  parts.EditableRegion,
		ExcerptPrefix:   parts.ExcerptPrefix,
		ExcerptSuffix:   parts.ExcerptSuffix,
		ResponsePrefill: parts.ResponsePrefill,
	}, finishReason, wrapMarkers)
}
