package transcript

import (
	"github.com/nwverse/persona-extensions/extensions/voice/internal/lazyre"
	"regexp"
)

// clippedNote matches the exact and approximate byte counts at the end of clipped tool input.
var clippedNote = lazyre.New(regexp.QuoteMeta(clipNotePrefix) + `≈?\d+` + regexp.QuoteMeta(clipNoteSuffix) + "$")

// clipped says whether any string in a tool input ends in the note clipJSON leaves where it cut.
func clipped(v any) bool {
	switch v := v.(type) {
	case string:
		return clippedNote.MatchString(v)
	case []any:
		for _, e := range v {
			if clipped(e) {
				return true
			}
		}
	case map[string]any:
		for _, e := range v {
			if clipped(e) {
				return true
			}
		}
	}
	return false
}
