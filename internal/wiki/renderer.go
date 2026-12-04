package wiki

// Renderer converts DokuWiki markup to output. To stay byte-compatible with
// the PHP implementation the renderer exposes the same handler events that
// inc/parser/renderer.php defines.
type Renderer interface {
	DocumentStart() string
	DocumentEnd() string
	Header(level int, text string) string
	ParagraphOpen() string
	ParagraphClose() string
	// Additional events will be added as the parser is implemented.
}
