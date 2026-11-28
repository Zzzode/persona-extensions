package transcript

// The Go and web file-change summaries recognize this suffix in tool inputs
// (clippedNote; web/src/lib/turn-changes.ts).
const (
	clipNotePrefix = "\n…（已截断，共 "
	clipNoteSuffix = " 字节）"
	clipNoteFormat = clipNotePrefix + "%d" + clipNoteSuffix
)
