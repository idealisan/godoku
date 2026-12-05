package api

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// phpSectionEdit mirrors the JSON payload in DokuWiki's <!-- EDIT{...} -->
// markers (Doku_Renderer_xhtml::finishSectionEdit).
type phpSectionEdit struct {
	Target          string `json:"target"`
	Name            string `json:"name"`
	Hid             string `json:"hid"`
	CodeblockOffset *int   `json:"codeblockOffset,omitempty"`
	SecID           int    `json:"secid"`
	Range           string `json:"range,omitempty"`
}

var (
	reTOCDiv   = regexp.MustCompile(`(?s)<!-- TOC START -->.*?<!-- TOC END -->\n?`)
	reSecEdit  = regexp.MustCompile(`(?s)<div class="secedit [^"]*">.*?</form></div>`)
	reHiddenIn = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"\s*/>`)
	reSecID    = regexp.MustCompile(`editbutton_(\d+)`)
)

// apiPageHTML converts a wiki.Renderer body into the string PHP's
// p_wiki_xhtml() returns for core.getPageHTML / wiki.getPageHTML:
//   - no TOC wrapper (TPL_ACT_RENDER adds it separately)
//   - no section-edit buttons: PHP emits <!-- EDIT{...} --> comments that
//     html_secedit() would turn into buttons only in the UI template.
func apiPageHTML(body string) string {
	body = reTOCDiv.ReplaceAllString(body, "")
	body = reSecEdit.ReplaceAllStringFunc(body, func(match string) string {
		edit := phpSectionEdit{Target: "section"}
		for _, m := range reHiddenIn.FindAllStringSubmatch(match, -1) {
			switch m[1] {
			case "target":
				edit.Target = strings.ToLower(html.UnescapeString(m[2]))
			case "name":
				edit.Name = html.UnescapeString(m[2])
			case "hid":
				edit.Hid = strings.ToLower(html.UnescapeString(m[2]))
			case "codeblockOffset":
				if n, err := strconv.Atoi(m[2]); err == nil {
					edit.CodeblockOffset = &n
				}
			case "range":
				edit.Range = html.UnescapeString(m[2])
			}
		}
		// PHP suppresses the marker entirely when name/hid are missing
		// (e.g. table pseudo-sections).
		if edit.Name == "" || edit.Hid == "" {
			return ""
		}
		// Recover the numeric section id from the editbutton_N class.
		if m := reSecID.FindStringSubmatch(match); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				edit.SecID = n
			}
		}
		payload, err := json.Marshal(edit)
		if err != nil {
			return ""
		}
		return "<!-- EDIT" + string(payload) + " -->"
	})
	// D-3: PHP's static footnote counter starts at 1 for the getPageHTML
	// call; the shared renderer may have advanced it on earlier renders.
	// Renumber footnote anchors (ids and visible numbers) so the first one
	// in this response is 1.
	body = renumberFootnotes(body)
	// PHP's document_end() removes empty paragraphs.
	return body
}

// apiFootnotesStartAtOne mirrors PHP's static footnote counter for the
// getPageHTML call: a fresh request renders with a renderer whose counter
// starts at 1. The shared parser keeps a process-wide counter, so reset it
// when the renderer supports it.
func apiFootnotesStartAtOne(s *Server) {
	if s == nil || s.Renderer == nil {
		return
	}
	if p, ok := s.Renderer.(interface{ SetFootnoteStart(int) }); ok {
		p.SetFootnoteStart(0)
	}
}

var reFootnoteID = regexp.MustCompile(`(fn__|fnt__)(\d+)`)

// renumberFootnotes remaps footnote ids to a contiguous 1-based sequence in
// document order (the first footnote referenced becomes 1).
func renumberFootnotes(body string) string {
	remap := map[string]string{}
	next := 1
	body = reFootnoteID.ReplaceAllStringFunc(body, func(match string) string {
		m := reFootnoteID.FindStringSubmatch(match)
		old := m[2]
		num, ok := remap[old]
		if !ok {
			num = strconv.Itoa(next)
			next++
			remap[old] = num
		}
		return m[1] + num
	})
	// Visible footnote labels like ">3)</a>" are tied to the same ids.
	return reFootnoteLabel.ReplaceAllStringFunc(body, func(match string) string {
		m := reFootnoteLabel.FindStringSubmatch(match)
		if num, ok := remap[m[1]]; ok {
			return ">" + num + ")</a>"
		}
		return match
	})
}

var reFootnoteLabel = regexp.MustCompile(`>(\d+)\)</a>`)

var _ = fmt.Sprintf
