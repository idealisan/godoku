package parser

import "strings"

// instruction mirrors a PHP parser handler call: [name, args, byte position].
type instruction struct {
	name string
	args []any
	pos  int
}

func call(name string, pos int, args ...any) instruction {
	return instruction{name: name, args: args, pos: pos}
}

func (in instruction) argAny(i int) any {
	if i >= len(in.args) {
		return ""
	}
	return in.args[i]
}

func (in instruction) stringArg(i int) string {
	if i >= len(in.args) {
		return ""
	}
	switch v := in.args[i].(type) {
	case string:
		return v
	default:
		return ""
	}
}

func (in instruction) intArg(i int) int {
	if i >= len(in.args) {
		return 0
	}
	switch v := in.args[i].(type) {
	case int:
		return v
	default:
		return 0
	}
}

func (in instruction) boolArg(i int) bool {
	if i >= len(in.args) {
		return false
	}
	switch v := in.args[i].(type) {
	case bool:
		return v
	default:
		return false
	}
}

var blockOpenCalls = map[string]bool{
	"header": true, "listu_open": true, "listo_open": true, "listo_open_start": true,
	"listitem_open": true, "listcontent_open": true, "table_open": true,
	"tablerow_open": true, "tablecell_open": true, "tableheader_open": true,
	"tablethead_open": true, "tabletbody_open": true, "tabletfoot_open": true,
	"quote_open": true, "code": true, "file": true, "hr": true,
	"preformatted": true, "rawhtml": true, "rss": true, "info": true,
}

var blockCloseCalls = map[string]bool{
	"header": true, "listu_close": true, "listo_close": true, "listo_open_start": true,
	"listitem_close": true, "listcontent_close": true, "table_close": true,
	"tablerow_close": true, "tablecell_close": true, "tableheader_close": true,
	"tablethead_close": true, "tabletbody_close": true, "tabletfoot_close": true,
	"quote_close": true, "code": true, "file": true, "hr": true,
	"preformatted": true, "rawhtml": true, "rss": true, "info": true,
}

var stackOpenCalls = map[string]bool{"section_open": true}
var stackCloseCalls = map[string]bool{"section_close": true}

// processBlocks is a port of DokuWiki's Handler\Block::process(): it inserts
// paragraph open/close calls and turns single EOLs into embedded "\n" cdata.
func processBlocks(calls []instruction) []instruction {
	out := make([]instruction, 0, len(calls)+8)
	inParagraph := false
	skipEOL := false
	trimNextCdataLeft := false

	openParagraph := func(pos int) {
		if inParagraph {
			return
		}
		out = append(out, call("p_open", pos))
		inParagraph = true
		skipEOL = true
		trimNextCdataLeft = true
	}
	closeParagraph := func(pos int) {
		if !inParagraph {
			return
		}
		content := ""
		i := len(out) - 1
		for ; i >= 0; i-- {
			if out[i].name == "p_open" {
				break
			} else if out[i].name == "cdata" {
				content += out[i].stringArg(0)
			} else {
				content = "found markup"
				break
			}
		}
		if strings.TrimSpace(content) == "" {
			out = out[:i]
		} else {
			last := len(out) - 1
			if last >= 0 && out[last].name == "cdata" {
				out[last].args[0] = strings.TrimRight(out[last].stringArg(0), "\n")
			}
			out = append(out, call("p_close", pos))
		}
		inParagraph = false
		skipEOL = true
		trimNextCdataLeft = false
	}
	addCall := func(c instruction) {
		if c.name == "cdata" && trimNextCdataLeft {
			c.args[0] = strings.TrimLeft(c.stringArg(0), " \t")
		}
		trimNextCdataLeft = false
		if c.name == "cdata" && len(out) > 0 && out[len(out)-1].name == "cdata" {
			out[len(out)-1].args[0] = out[len(out)-1].stringArg(0) + c.stringArg(0)
		} else {
			out = append(out, c)
		}
	}

	openParagraph(0)
	for i, c := range calls {
		switch {
		case stackCloseCalls[c.name]:
			closeParagraph(c.pos)
			out = append(out, c)
			openParagraph(c.pos)
		case stackOpenCalls[c.name]:
			closeParagraph(c.pos)
			out = append(out, c)
			openParagraph(c.pos)
		case blockCloseCalls[c.name]:
			closeParagraph(c.pos)
			out = append(out, c)
			openParagraph(c.pos)
		case blockOpenCalls[c.name]:
			closeParagraph(c.pos)
			out = append(out, c)
		case c.name == "eol":
			if !skipEOL {
				if i+1 < len(calls) && calls[i+1].name == "eol" {
					closeParagraph(c.pos)
					openParagraph(c.pos)
				} else {
					if len(out) > 0 && out[len(out)-1].name == "cdata" {
						out[len(out)-1].args[0] = strings.TrimRight(out[len(out)-1].stringArg(0), " \t")
					}
					addCall(call("cdata", c.pos, "\n"))
					trimNextCdataLeft = true
				}
			}
		default:
			addCall(c)
			skipEOL = false
		}
	}
	pos := 0
	if len(calls) > 0 {
		pos = calls[len(calls)-1].pos
	}
	closeParagraph(pos)
	return out
}
