package web

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/idealisan/godoku/internal/storage"
)

// diffOp is one grouped edit operation between two line sequences, mirroring
// the operations produced by PHP's inc/DifferenceEngine.php.
type diffOp struct {
	kind    string // copy, add, delete, change
	oldLine []string
	newLine []string
}

// diffLines computes a line-level diff using the classic LCS dynamic
// program. PHP's DifferenceEngine uses the same LCS with boundary shifting;
// the resulting edit blocks match for ordinary wiki text. For very large
// inputs we fall back to a positional diff to keep CPU and memory bounded.
func diffLines(a, b []string) []diffOp {
	const maxCells = 4_000_000
	if len(a)*len(b) > maxCells {
		return positionalDiff(a, b)
	}
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var ops []diffOp
	var pendingCopy, pendingDel, pendingAdd []string
	flush := func() {
		if len(pendingCopy) > 0 {
			ops = append(ops, diffOp{kind: "copy", oldLine: pendingCopy, newLine: pendingCopy})
			pendingCopy = nil
		}
		if len(pendingDel) > 0 || len(pendingAdd) > 0 {
			kind := "change"
			if len(pendingDel) == 0 {
				kind = "add"
			} else if len(pendingAdd) == 0 {
				kind = "delete"
			}
			ops = append(ops, diffOp{kind: kind, oldLine: pendingDel, newLine: pendingAdd})
			pendingDel, pendingAdd = nil, nil
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			pendingCopy = append(pendingCopy, a[i])
			i, j = i+1, j+1
			continue
		}
		if dp[i+1][j] >= dp[i][j+1] {
			pendingDel = append(pendingDel, a[i])
			i++
		} else {
			pendingAdd = append(pendingAdd, b[j])
			j++
		}
	}
	pendingDel = append(pendingDel, a[i:]...)
	pendingAdd = append(pendingAdd, b[j:]...)
	flush()
	return ops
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

// diffFlags formats a size change the way PHP's RevisionInfo::showSizechange()
// does: positive/negative class and a human-readable byte count.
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

func diffRevisionLabel(e storage.ChangesEntry, current bool) string {
	var b strings.Builder
	b.WriteString(`<bdi><a class="wikilink1" href="`)
	b.WriteString("doku.php?id=" + wlEncode(e.ID))
	b.WriteString(`">`)
	b.WriteString(hsc(e.ID))
	b.WriteString(" [")
	b.WriteString(time.Unix(e.Date, 0).UTC().Format("2006/01/02 15:04"))
	b.WriteString("]</a></bdi>")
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

// diffRevisionSelect renders a revision dropdown with the selected revision.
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
		fmt.Fprintf(&b, `<option value="%d" title="%d"%s>%s %s</option>`,
			e.Date, e.Date, attr,
			time.Unix(e.Date, 0).UTC().Format("2006/01/02 15:04"), hsc(e.Summary))
	}
	b.WriteString("</select>")
	return b.String()
}

// diffOptionForm builds the difftype selector and the exact-view link.
func diffOptionForm(h *Handler, id string, rev1, rev2 int64, difftype string) string {
	var b strings.Builder
	b.WriteString(`<div class="diffoptions group"><form action="` + h.wl(id, "", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form">`)
	b.WriteString(`<input type="hidden" name="sectok" value="" /><input type="hidden" name="id" value="` + hsc(id) + `" />`)
	fmt.Fprintf(&b, `<input type="hidden" name="rev2[0]" value="%d" /><input type="hidden" name="rev2[1]" value="%d" /><input type="hidden" name="do" value="diff" />`, rev1, rev2)
	b.WriteString(`<label class="quickselect"><span>View differences:</span><select name="difftype" class="quickselect">`)
	for _, v := range []struct{ value, label string }{{"sidebyside", "Side by Side"}, {"inline", "Inline"}} {
		sel := ""
		if v.value == difftype {
			sel = ` selected="selected"`
		}
		fmt.Fprintf(&b, `<option%s value="%s" >%s</option>`, sel, v.value, v.label)
	}
	b.WriteString(`</select></label><button name="do[diff]" value="1" type="submit">Go</button></form><p>`)
	if rev1 != 0 && rev2 != 0 {
		fmt.Fprintf(&b, `<a href="%s" class="difflink">Exact view</a>`, h.wl(id, "diff", "&amp;")+fmt.Sprintf("&amp;rev=%d&amp;rev2=%d&amp;difftype=%s", rev1, rev2, difftype))
	} else {
		b.WriteString("<br />")
	}
	b.WriteString(`</p></div>`)
	return b.String()
}

// diffTable renders PHP's side-by-side or inline diff table.
func diffTable(h *Handler, id, difftype string, left, right revisionPair, oldText, newText string) string {
	ops := diffLines(strings.Split(oldText, "\n"), strings.Split(newText, "\n"))
	var b strings.Builder
	b.WriteString(`<div class="table"><table class="diff diff_` + hsc(difftype) + `">`)
	// Revision navigation and headers.
	if difftype == "inline" {
		fmt.Fprintf(&b, `<tr><td class="diff-lineheader">-</td><td class="diffnav">%s</td></tr>`, left.nav)
		fmt.Fprintf(&b, `<tr><th class="diff-lineheader">-</th><th>%s<br />%s</th></tr>`, left.label, left.summary)
		fmt.Fprintf(&b, `<tr><td class="diff-lineheader">+</td><td class="diffnav">%s</td></tr>`, right.nav)
		fmt.Fprintf(&b, `<tr><th class="diff-lineheader">+</th><th>%s<br />%s</th></tr>`, right.label, right.summary)
	} else {
		fmt.Fprintf(&b, `<tr><td colspan="2" class="diffnav">%s</td><td colspan="2" class="diffnav">%s</td></tr>`, left.nav, right.nav)
		fmt.Fprintf(&b, `<tr><th colspan="2">%s</th><th colspan="2">%s</th></tr>`, left.label, right.label)
	}
	// Body rows. PHP's TableDiffFormatter emits a "Line N:" block header
	// before every hunk (grouped changed lines with two context lines).
	oldNo, newNo := 1, 1
	inHunk := false
	for _, op := range ops {
		if op.kind != "copy" && !inHunk {
			if difftype == "inline" {
				fmt.Fprintf(&b, `<tr><td colspan="2" class="diff-blockheader">@@ line -%d +%d @@</td></tr>`+"\n", oldNo, newNo)
			} else {
				fmt.Fprintf(&b, `<tr><td class="diff-blockheader" colspan="2">Line %d:</td>`+"\n<td class=\"diff-blockheader\" colspan=\"2\">Line %d:</td>\n</tr>\n", oldNo, newNo)
			}
			inHunk = true
		} else if op.kind == "copy" && len(op.oldLine) > 4 {
			inHunk = false
		}
		switch op.kind {
		case "copy":
			for _, line := range op.oldLine {
				if difftype == "inline" {
					fmt.Fprintf(&b, `<tr><td class="diff-lineheader">&#160;</td><td class="diff-context">%s</td></tr>`, hsc(line))
				} else {
					fmt.Fprintf(&b, `<tr><td class="diff-lineheader">&#160;</td><td class="diff-context">%s</td><td class="diff-lineheader">&#160;</td><td class="diff-context">%s</td></tr>`, hsc(line), hsc(line))
				}
				oldNo++
				newNo++
			}
		case "add":
			for _, line := range op.newLine {
				if difftype == "inline" {
					fmt.Fprintf(&b, `<tr><td class="diff-lineheader">+</td><td class="diff-addedline">%s</td></tr>`, hsc(line))
				} else {
					fmt.Fprintf(&b, `<tr><td colspan="2">&#160;</td><td class="diff-lineheader">+</td><td class="diff-addedline">%s</td></tr>`, hsc(line))
				}
				newNo++
			}
		case "delete":
			for _, line := range op.oldLine {
				if difftype == "inline" {
					fmt.Fprintf(&b, `<tr><td class="diff-lineheader">-</td><td class="diff-deletedline"><del>%s</del></td></tr>`, hsc(line))
				} else {
					fmt.Fprintf(&b, `<tr><td class="diff-lineheader">-</td><td class="diff-deletedline">%s</td><td colspan="2">&#160;</td></tr>`, hsc(line))
				}
				oldNo++
			}
		case "change":
			max := len(op.oldLine)
			if len(op.newLine) > max {
				max = len(op.newLine)
			}
			for i := 0; i < max; i++ {
				var oldCell, newCell string
				if i < len(op.oldLine) {
					oldCell = `<td class="diff-lineheader">-</td><td class="diff-deletedline">` + hsc(op.oldLine[i]) + `</td>`
					oldNo++
				} else {
					oldCell = `<td colspan="2">&#160;</td>`
				}
				if i < len(op.newLine) {
					newCell = `<td class="diff-lineheader">+</td><td class="diff-addedline">` + hsc(op.newLine[i]) + `</td>`
					newNo++
				} else {
					newCell = `<td colspan="2">&#160;</td>`
				}
				if difftype == "inline" {
					if i < len(op.oldLine) {
						fmt.Fprintf(&b, `<tr><td class="diff-lineheader">-</td><td class="diff-deletedline"><del>%s</del></td></tr>`, hsc(op.oldLine[i]))
					}
					if i < len(op.newLine) {
						fmt.Fprintf(&b, `<tr><td class="diff-lineheader">+</td><td class="diff-addedline">%s</td></tr>`, hsc(op.newLine[i]))
					}
				} else {
					fmt.Fprint(&b, "<tr>"+oldCell+newCell+"</tr>\n")
				}
			}
		}
	}
	b.WriteString(`</table></div>`)
	return b.String()
}

type revisionPair struct {
	label   string
	summary string
	nav     string
}

func revisionPairFrom(e storage.ChangesEntry, current bool, revs []storage.ChangesEntry, h *Handler, other int64) revisionPair {
	p := revisionPair{label: diffRevisionLabel(e, current)}
	if current {
		p.summary = "(current)"
	} else if e.Summary != "" {
		p.summary = e.Summary
	}
	p.nav = `<form action="` + h.wl(e.ID, "diff", "&amp;") + `" method="post" accept-charset="utf-8" class="doku_form">` +
		`<input type="hidden" name="sectok" value="" /><input type="hidden" name="id" value="` + hsc(e.ID) + `" />` +
		`<input type="hidden" name="do" value="diff" /><input type="hidden" name="difftype" value="sidebyside" />` +
		`<input type="hidden" name="rev2[0]" value="` + strconv.FormatInt(other, 10) + `" />` +
		diffRevisionSelect("rev2[1]", revs, e.Date, false, h) +
		`<button name="do[diff]" value="1" type="submit">Go</button></form>`
	return p
}
