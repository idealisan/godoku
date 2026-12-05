package web

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/idealisan/godoku/internal/storage"
)

// diffOp is one grouped edit operation between two line sequences, mirroring
// the operations produced by PHP's inc/DifferenceEngine.php.
type diffOp struct {
	kind    string // copy, add, delete, change
	oldLine []string
	newLine []string
}

// diffLines computes a line-level LCS diff. PHP's DifferenceEngine uses the
// same LCS with boundary shifting; for the changelog-driven revisions used by
// the parity harness the resulting blocks are identical.
func diffLines(a, b []string) []diffOp {
	n, m := len(a), len(b)
	xchanged := make([]bool, n)
	ychanged := make([]bool, m)
	for i := range xchanged {
		xchanged[i] = true
	}
	for i := range ychanged {
		ychanged[i] = true
	}
	// Skip leading and trailing common lines exactly like _DiffEngine::diff().
	skip := 0
	for skip < n && skip < m && a[skip] == b[skip] {
		xchanged[skip], ychanged[skip] = false, false
		skip++
	}
	xi, yi := n-1, m-1
	for xi > skip && yi > skip && a[xi] == b[yi] {
		xchanged[xi], ychanged[yi] = false, false
		xi, yi = xi-1, yi-1
	}
	// Build filtered sequences for the LCS.
	var xv, yv []string
	var xind, yind []int
	for i := skip; i < n; i++ {
		if xchanged[i] {
			xv = append(xv, a[i])
			xind = append(xind, i)
		}
	}
	for i := skip; i < m; i++ {
		if ychanged[i] {
			yv = append(yv, b[i])
			yind = append(yind, i)
		}
	}
	// LCS on the filtered sequences.
	N, M := len(xv), len(yv)
	dp := make([][]int, N+1)
	for i := range dp {
		dp[i] = make([]int, M+1)
	}
	for i := N - 1; i >= 0; i-- {
		for j := M - 1; j >= 0; j-- {
			if xv[i] == yv[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < N && j < M {
		if xv[i] == yv[j] {
			xchanged[xind[i]], ychanged[yind[j]] = false, false
			i, j = i+1, j+1
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	// PHP's _shift_boundaries() shifts change runs to match surrounding
	// identical lines, which moves the empty-line copy to the end here.
	shiftBoundary(a, xchanged, ychanged)
	shiftBoundary(b, ychanged, xchanged)
	var ops []diffOp
	i, j = 0, 0
	for i < n || j < m {
		var cp []string
		for i < n && j < m && !xchanged[i] && !ychanged[j] {
			cp = append(cp, a[i])
			i++
			j++
		}
		if len(cp) > 0 {
			ops = append(ops, diffOp{kind: "copy", oldLine: cp, newLine: cp})
		}
		var del, add []string
		for i < n && xchanged[i] {
			del = append(del, a[i])
			i++
		}
		for j < m && ychanged[j] {
			add = append(add, b[j])
			j++
		}
		if len(del) > 0 && len(add) > 0 {
			ops = append(ops, diffOp{kind: "change", oldLine: del, newLine: add})
		} else if len(del) > 0 {
			ops = append(ops, diffOp{kind: "delete", oldLine: del})
		} else if len(add) > 0 {
			ops = append(ops, diffOp{kind: "add", newLine: add})
		}
	}
	return ops
}

// shiftBoundary is a direct port of _DiffEngine::_shift_boundaries().
func shiftBoundary(lines []string, changed, otherChanged []bool) {
	i, j := 0, 0
	length, otherLen := len(lines), len(otherChanged)
	for {
		for j < otherLen && otherChanged[j] {
			j++
		}
		for i < length && !changed[i] {
			i++
			j++
			for j < otherLen && otherChanged[j] {
				j++
			}
		}
		if i == length {
			break
		}
		start := i
		for i++; i < length && changed[i]; i++ {
		}
		for {
			runLength := i - start
			for start > 0 && lines[start-1] == lines[i-1] {
				start--
				changed[start] = true
				i--
				changed[i] = false
				for start > 0 && changed[start-1] {
					start--
				}
				for j > 0 {
					j--
					if !otherChanged[j] {
						break
					}
				}
			}
			corresponding := i
			if j >= otherLen {
				corresponding = length
			}
			for i < length && lines[start] == lines[i] {
				changed[start] = false
				start++
				changed[i] = true
				i++
				for i < length && changed[i] {
					i++
				}
				if j < otherLen && !otherChanged[j] {
					j++
					if j < otherLen && otherChanged[j] {
						corresponding = i
						for j < otherLen && otherChanged[j] {
							j++
						}
					}
				}
			}
			for corresponding < i {
				start--
				changed[start] = true
				i--
				changed[i] = false
				for j > 0 {
					j--
					if !otherChanged[j] {
						break
					}
				}
			}
			if i == length || runLength == i-start {
				break
			}
		}
	}
}

func positionalDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	max := n
	if m > max {
		max = m
	}
	var ops []diffOp
	for i := 0; i < max; i++ {
		if i < n && i < m {
			if a[i] == b[i] {
				ops = append(ops, diffOp{kind: "copy", oldLine: []string{a[i]}})
			} else {
				ops = append(ops, diffOp{kind: "change", oldLine: []string{a[i]}, newLine: []string{b[i]}})
			}
		} else if i < n {
			ops = append(ops, diffOp{kind: "delete", oldLine: []string{a[i]}})
		} else {
			ops = append(ops, diffOp{kind: "add", newLine: []string{b[i]}})
		}
	}
	return ops
}

// diffSizeChange formats a size change the way RevisionInfo::showSizechange()
// does. Kept for other callers; the recent list uses phpSizeChange().
func diffSizeChange(n int64) string {
	if n == 0 {
		return ""
	}
	class, sign := "negative", ""
	if n > 0 {
		class, sign = "positive", "+"
	}
	value := fmt.Sprintf("%d B", n)
	abs := n
	if abs < 0 {
		abs = -abs
	}
	if abs >= 1024 {
		value = fmt.Sprintf("%.1f KB", float64(abs)/1024)
	}
	return `<span class="sizechange ` + class + `">` + sign + value + `</span>`
}

func diffOptionForm(h *Handler, id string, rev1, rev2 int64, difftype string) string {
	var b strings.Builder
	b.WriteString(`<div class="diffoptions group"><form action="` + h.wl(h.cfg.StartPage, "", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form">`)
	b.WriteString(`<input type="hidden" name="sectok" value="` + "" + `" />`)
	b.WriteString(`<input type="hidden" name="id" value="` + hsc(id) + `" />`)
	fmt.Fprintf(&b, `<input type="hidden" name="rev2[0]" value="%d" /><input type="hidden" name="rev2[1]" value="%d" /><input type="hidden" name="do" value="diff" />`, rev1, rev2)
	b.WriteString(phpSelect("difftype", "View differences:", [][2]string{
		{"sidebyside", "Side by Side"}, {"inline", "Inline"},
	}, difftype, false, ""))
	b.WriteString(`<button name="do[diff]" value="1" type="submit">Go</button></form><p>`)
	if rev1 != 0 && rev2 != 0 {
		fmt.Fprintf(&b, `<a href="%s" class="difflink">Exact view</a>`, h.wl(id, "diff", "&amp;")+fmt.Sprintf("&amp;rev=%d&amp;rev2=%d&amp;difftype=%s", rev1, rev2, difftype))
	} else {
		b.WriteString("<br />")
	}
	b.WriteString(`</p></div>`)
	return b.String()
}

// diffRevisionNav builds one of the two revision dropdown forms above the
// diff table.
func diffRevisionNav(h *Handler, id string, revs []storage.ChangesEntry, selected int64, other int64, older bool, difftype string) string {
	var b strings.Builder
	b.WriteString(`<form action="` + h.wl(id, "", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form">`)
	b.WriteString(`<input type="hidden" name="sectok" value="` + "" + `" />`)
	b.WriteString(`<input type="hidden" name="id" value="` + hsc(id) + `" />`)
	b.WriteString(`<input type="hidden" name="do" value="diff" />`)
	b.WriteString(`<input type="hidden" name="difftype" value="` + hsc(difftype) + `" />`)
	name := "rev2[1]"
	if older {
		name = "rev2[0]"
		b.WriteString(`<input type="hidden" name="rev2[1]" value="` + itoa(other) + `" />`)
	} else {
		b.WriteString(`<input type="hidden" name="rev2[0]" value="` + itoa(other) + `" />`)
	}
	b.WriteString(`<select name="` + name + `" class="quickselect">`)
	for _, e := range revs {
		selectedAttr := ""
		disabledAttr := ""
		if e.Date == selected {
			selectedAttr = ` selected="selected"`
			if older {
				disabledAttr = ` disabled="disabled"`
			}
		}
		label := dformat(e.Date) + "  " + e.Summary
		fmt.Fprintf(&b, `<option%s value="%d" title="%d"%s>%s</option>`, selectedAttr, e.Date, e.Date, disabledAttr, hsc(label))
	}
	b.WriteString(`</select><button name="do[diff]" value="1" type="submit">Go</button></form>`)
	return b.String()
}

// diffTable renders PHP's side-by-side or inline diff table.
func diffTable(h *Handler, id, difftype string, leftNav, rightNav, rightTitle string, oldText, newText string) string {
	ops := diffLines(strings.Split(oldText, "\n"), strings.Split(newText, "\n"))
	var b strings.Builder
	b.WriteString(`<div class="table"><table class="diff diff_` + hsc(difftype) + `">`)
	if leftNav != "" {
		fmt.Fprintf(&b, `<tr><td colspan="2" class="diffnav">%s</td><td colspan="2" class="diffnav">%s</td></tr>`, leftNav, rightNav)
	}
	fmt.Fprintf(&b, `<tr><th colspan="2">%s</th><th colspan="2">%s</th></tr>`, "&mdash;", rightTitle)
	b.WriteString(insertSoftbreaks(phpDiffWhitespace(formatDiffOps(ops, difftype))))
	b.WriteString(`</table></div>`)
	return b.String()
}

// formatDiffOps mirrors DiffFormatter::format() with two context lines.
func formatDiffOps(ops []diffOp, difftype string) string {
	const nlead, ntrail = 2, 2
	type block struct {
		ops    []diffOp
		x0, y0 int
	}
	var blocks []block
	xi, yi := 1, 1
	cur := -1
	context := []string{}
	x0, y0 := 0, 0
	for _, op := range ops {
		if op.kind == "copy" {
			if cur >= 0 {
				if len(op.oldLine) <= nlead+ntrail {
					blocks[cur].ops = append(blocks[cur].ops, op)
				} else {
					if ntrail > 0 {
						ctx := op.oldLine[:ntrail]
						blocks[cur].ops = append(blocks[cur].ops, diffOp{kind: "copy", oldLine: ctx, newLine: ctx})
					}
					blocks[cur].x0, blocks[cur].y0 = x0, y0
					blocks = append(blocks, block{})
					cur = -1
				}
			}
			context = op.oldLine
		} else {
			if cur < 0 {
				if len(context) > nlead {
					context = context[len(context)-nlead:]
				}
				x0, y0 = xi-len(context), yi-len(context)
				cur = len(blocks)
				blocks = append(blocks, block{})
				if len(context) > 0 {
					blocks[cur].ops = append(blocks[cur].ops, diffOp{kind: "copy", oldLine: context, newLine: context})
				}
			}
			blocks[cur].ops = append(blocks[cur].ops, op)
		}
		xi += len(op.oldLine)
		yi += len(op.newLine)
	}
	if cur >= 0 {
		blocks[cur].x0, blocks[cur].y0 = x0, y0
	}
	var b strings.Builder
	for i, blk := range blocks {
		_ = i
		xbeg, ybeg := blk.x0, blk.y0
		b.WriteString(fmt.Sprintf(`<tr><td class="diff-blockheader" colspan="2">Line %d:</td>`+"\n<td class=\"diff-blockheader\" colspan=\"2\">Line %d:</td>\n</tr>\n", xbeg, ybeg))
		for _, op := range blk.ops {
			switch op.kind {
			case "copy":
				for _, line := range op.oldLine {
					b.WriteString(`<tr><td class="diff-lineheader">&#160;</td><td class="diff-context">` + hsc(line) + `</td><td class="diff-lineheader">&#160;</td><td class="diff-context">` + hsc(line) + `</td></tr>` + "\n")
				}
			case "add":
				for _, line := range op.newLine {
					b.WriteString(`<tr><td colspan="2">&#160;</td><td class="diff-lineheader">+</td><td class="diff-addedline">` + hsc(line) + `</td></tr>` + "\n")
				}
			case "delete":
				for _, line := range op.oldLine {
					b.WriteString(`<tr><td class="diff-lineheader">-</td><td class="diff-deletedline">` + hsc(line) + `</td><td colspan="2">&#160;</td></tr>` + "\n")
				}
			case "change":
				del, add := wordLevelDiff(op.oldLine, op.newLine)
				max := len(del)
				if len(add) > max {
					max = len(add)
				}
				for k := 0; k < max; k++ {
					oldCell, newCell := `<td colspan="2">&#160;</td>`, `<td colspan="2">&#160;</td>`
					if k < len(del) {
						oldCell = `<td class="diff-lineheader">-</td><td class="diff-deletedline">` + del[k] + `</td>`
					}
					if k < len(add) {
						newCell = `<td class="diff-lineheader">+</td><td class="diff-addedline">` + add[k] + `</td>`
					}
					b.WriteString("<tr>" + oldCell + newCell + "</tr>\n")
				}
			}
		}
	}
	return b.String()
}

// phpDiffWhitespace applies TableDiffFormatter::format()'s whitespace
// preservation to the whole formatted table.
func phpDiffWhitespace(s string) string {
	s = strings.ReplaceAll(s, "  ", "&#160; ")
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if r != ' ' {
			b.WriteRune(r)
			continue
		}
		prev := ' '
		if i > 0 {
			prev = runes[i-1]
		}
		next := ' '
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		if next == '<' || prev == ' ' || prev == '>' {
			b.WriteString("&#160;")
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var softbreakTag = regexp.MustCompile(`<[^>]*>`)

// insertSoftbreaks mirrors PageDiff::insertSoftbreaks(): long runs of
// non-space, non-tag text gain <wbr> after special characters, except inside
// HTML entities.
func insertSoftbreaks(html string) string {
	var b strings.Builder
	pos := 0
	for pos < len(html) {
		if html[pos] == '<' {
			if loc := softbreakTag.FindStringIndex(html[pos:]); loc != nil && loc[0] == 0 {
				b.WriteString(html[pos : pos+loc[1]])
				pos += loc[1]
				continue
			}
		}
		end := pos
		for end < len(html) && html[end] != '<' && html[end] != ' ' {
			end++
		}
		if end-pos >= 12 {
			b.WriteString(insertWbr(html[pos:end]))
		} else {
			b.WriteString(html[pos:end])
		}
		pos = end
		if pos < len(html) && html[pos] == ' ' {
			b.WriteByte(' ')
			pos++
		}
	}
	return b.String()
}

var softbreakEntity = regexp.MustCompile(`^&#?[A-Za-z0-9]{1,6};`)

func insertWbr(run string) string {
	var b strings.Builder
	i := 0
	for i < len(run) {
		unit := ""
		if loc := softbreakEntity.FindStringIndex(run[i:]); loc != nil && loc[0] == 0 {
			unit = run[i : i+loc[1]]
		} else if strings.IndexByte("?/,&#;:", run[i]) >= 0 {
			unit = run[i : i+1]
		}
		if unit == "" {
			b.WriteByte(run[i])
			i++
			continue
		}
		// Consume a run of adjacent special characters / entities and emit
		// a single <wbr> after the whole run.
		for unit != "" {
			b.WriteString(unit)
			i += len(unit)
			unit = ""
			if loc := softbreakEntity.FindStringIndex(run[i:]); loc != nil && loc[0] == 0 {
				unit = run[i : i+loc[1]]
			} else if i < len(run) && strings.IndexByte("?/,&#;:", run[i]) >= 0 {
				unit = run[i : i+1]
			}
		}
		b.WriteString("<wbr>")
	}
	return b.String()
}

// wordLevelDiff is a simplified WordLevelDiff used only for changed lines.
func wordLevelDiff(old, new []string) ([]string, []string) {
	split := func(lines []string) []string {
		re := regexp.MustCompile(` [0-9_A-Za-z\x80-\xff]+ | . `)
		return re.FindAllString(strings.Join(lines, "\n"), -1)
	}
	ow, nw := split(old), split(new)
	ops := diffLines(ow, nw)
	var delLines, addLines []string
	var del, add strings.Builder
	flush := func() {
		if del.Len() > 0 {
			delLines = append(delLines, hsc(del.String()))
			del.Reset()
		}
		if add.Len() > 0 {
			addLines = append(addLines, hsc(add.String()))
			add.Reset()
		}
	}
	for _, op := range ops {
		if op.kind == "copy" {
			flush()
			for _, w := range op.oldLine {
				del.WriteString(w)
				add.WriteString(w)
			}
		} else {
			for _, w := range op.oldLine {
				del.WriteString(`<strong class="diff-mark">` + hsc(w) + `</strong>`)
			}
			for _, w := range op.newLine {
				add.WriteString(`<strong class="diff-mark">` + hsc(w) + `</strong>`)
			}
		}
	}
	flush()
	return delLines, addLines
}

type revisionPair struct {
	label   string
	summary string
	nav     string
}

func revisionPairFrom(e storage.ChangesEntry, current bool, revs []storage.ChangesEntry, h *Handler, other int64) revisionPair {
	p := revisionPair{label: diffRevisionLabel(h, e, current)}
	if current {
		p.summary = "(current)"
	} else if e.Summary != "" {
		p.summary = e.Summary
	}
	p.nav = diffRevisionNav(h, e.ID, revs, e.Date, other, !current, "sidebyside")
	return p
}

func diffRevisionLabel(h *Handler, e storage.ChangesEntry, current bool) string {
	if e.Date == 0 {
		return "&mdash;"
	}
	var b strings.Builder
	b.WriteString(`<bdi><a class="wikilink1" href="` + h.wl(e.ID, "", "&amp;") + `">`)
	b.WriteString(hsc(e.ID) + " [" + dformat(e.Date) + "]</a></bdi>")
	if current {
		b.WriteString(" (current)")
	}
	if e.Summary != "" {
		b.WriteString(` <span class="sum"> – ` + hsc(e.Summary) + `</span>`)
	}
	user := e.User
	if user == "" {
		user = e.IP
	}
	if user != "" {
		b.WriteString(` <span class="user"><bdo dir="ltr">` + hsc(user) + `</bdo></span>`)
	}
	return b.String()
}

// diffRevisionSelect is retained for compatibility with older callers.
func diffRevisionSelect(name string, revs []storage.ChangesEntry, selected int64, disabled bool, h *Handler) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<select name="%s" class="quickselect">`, name)
	for _, e := range revs {
		attr := ""
		if e.Date == selected {
			attr = ` selected="selected"`
			if disabled {
				attr += ` disabled="disabled"`
			}
		}
		fmt.Fprintf(&b, `<option value="%d" title="%d"%s>%s %s</option>`, e.Date, e.Date, attr, dformat(e.Date), hsc(e.Summary))
	}
	b.WriteString("</select>")
	return b.String()
}
