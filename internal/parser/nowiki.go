package parser

import "strings"

// nowikiNewline is an internal sentinel used to keep newlines inside a
// cross-line <nowiki>…</nowiki> or %%…%% block intact through block parsing.
// A single sentinel byte keeps byte offsets (used in section-edit ranges)
// identical to the original source.
const nowikiNewline = "\x01"

// protectCrossLineNowiki replaces newlines inside cross-line unformatted
// blocks with a sentinel. Inline cdata/unformatted output restores them.
func protectCrossLineNowiki(text string) string {
	var b strings.Builder
	i := 0
	for i < len(text) {
		// Look for an opening tag with a matching close later in the document.
		open := ""
		close := ""
		if strings.HasPrefix(text[i:], "<nowiki>") {
			open, close = "<nowiki>", "</nowiki>"
		} else if strings.HasPrefix(text[i:], "%%") {
			open, close = "%%", "%%"
		}
		if open == "" {
			b.WriteByte(text[i])
			i++
			continue
		}
		endRel := strings.Index(text[i+len(open):], close)
		if endRel < 0 {
			b.WriteByte(text[i])
			i++
			continue
		}
		block := text[i : i+len(open)+endRel+len(close)]
		// Only protect blocks that actually span a line boundary.
		if strings.Contains(block, "\n") {
			block = strings.ReplaceAll(block, "\n", nowikiNewline)
		}
		b.WriteString(block)
		i += len(text[i : i+len(open)+endRel+len(close)])
	}
	return b.String()
}

// restoreNowikiNewlines reverses protectCrossLineNowiki on rendered text.
func restoreNowikiNewlines(s string) string {
	// Strip one indent level from nowiki continuation lines (PHP paragraph
	// handler), then restore the newline. Offsets stay intact because this
	// adjustment happens on the rendered output, not the source.
	s = strings.ReplaceAll(s, nowikiNewline+"  ", nowikiNewline)
	return strings.ReplaceAll(s, nowikiNewline, "\n")
}
