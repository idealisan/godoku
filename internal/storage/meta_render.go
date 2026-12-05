package storage

import (
	"regexp"
	"strings"
)

// This file renders the file-backed metadata fields that PHP's DokuWiki
// renderer writes into data/meta/<id>.meta: title, description.tableofcontents,
// description.abstract, relation and internal. Keeping them in the store
// avoids importing the renderer package (which would create an import cycle).

var (
	metaHeadingRE = regexp.MustCompile(`(?m)^={1,6}\s*(.+?)\s*={1,6}\s*$`)
	metaLinkRE    = regexp.MustCompile(`\[\[([^\]|#]+)(?:#[^\]|]*)?(?:\|([^\]]+))?\]\]`)
	metaMediaRE   = regexp.MustCompile(`\{\{([^|}]+)(?:\|[^}]*)?\}\}`)
	metaFirstImg  = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|svg|webp)$`)
)

// renderedMeta is the subset of PHP's rendered metadata we can derive from
// the raw wiki source without a full renderer.
type renderedMeta struct {
	Title    string
	TOC      PHPValue
	Abstract string
	Relation PHPValue
	Internal PHPValue
}

func renderMeta(id string, text string, pageExists func(string) bool) renderedMeta {
	rm := renderedMeta{}
	headings := metaHeadingRE.FindAllStringSubmatch(text, -1)
	toc := PHPValue{Type: 'a'}
	var plainLines []string
	for _, m := range headings {
		title := strings.TrimSpace(m[1])
		level := len(m[0]) - len(strings.TrimLeft(m[0], "="))
		// PHP only stores levels 1..3 in the TOC by default, but keeps all
		// headings as plain text for the abstract.
		if level <= 3 {
			entry := PHPValue{Type: 'a'}
			entry = phpArraySet(entry, phpString("hid"), phpString(CleanID(title)))
			entry = phpArraySet(entry, phpString("title"), phpString(title))
			entry = phpArraySet(entry, phpString("type"), phpString("ul"))
			entry = phpArraySet(entry, phpString("level"), phpInt(int64(level)))
			toc = phpArrayAdd(toc, phpInt(int64(len(toc.Keys))), entry)
		}
		if rm.Title == "" {
			rm.Title = title
		}
	}
	rm.TOC = toc

	// A minimal plain-text rendering: strip wiki markup, keep link captions.
	plain := text
	plain = metaLinkRE.ReplaceAllStringFunc(plain, func(s string) string {
		m := metaLinkRE.FindStringSubmatch(s)
		if len(m) > 2 && m[2] != "" {
			return m[2]
		}
		if len(m) > 1 {
			return m[1]
		}
		return s
	})
	plain = metaMediaRE.ReplaceAllStringFunc(plain, func(s string) string {
		m := metaMediaRE.FindStringSubmatch(s)
		if len(m) > 1 {
			return m[1]
		}
		return s
	})
	var cleaned []string
	for _, line := range strings.Split(plain, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if metaHeadingRE.MatchString(line) {
			continue
		}
		line = strings.TrimLeft(line, "=*- ")
		cleaned = append(cleaned, line)
	}
	_ = plainLines
	// PHP's metadata renderer keeps paragraph breaks as they appear in the
	// source (one blank line between paragraphs), not two newlines per line.
	abstract := strings.Join(cleaned, "\n")
	if rm.Title != "" {
		abstract = rm.Title + "\n" + abstract
	}
	if len([]rune(abstract)) > 500 {
		abstract = string([]rune(abstract)[:500]) + "…"
	}
	rm.Abstract = abstract

	// relation.references / relation.media / relation.firstimage.
	references := PHPValue{Type: 'a'}
	media := PHPValue{Type: 'a'}
	firstImage := ""
	for _, m := range metaLinkRE.FindAllStringSubmatch(text, -1) {
		target := CleanID(m[1])
		if target == "" {
			continue
		}
		if references.Has(target) {
			continue
		}
		references = phpArraySet(references, phpString(target), phpBool(pageExists(target)))
	}
	for _, m := range metaMediaRE.FindAllStringSubmatch(text, -1) {
		mid := CleanID(m[1])
		if mid == "" {
			continue
		}
		media = phpArraySet(media, phpString(mid), phpBool(true))
		if firstImage == "" && metaFirstImg.MatchString(mid) {
			firstImage = mid
		}
	}
	relation := PHPValue{Type: 'a'}
	if len(references.Keys) > 0 {
		relation = phpArraySet(relation, phpString("references"), references)
	}
	if len(media.Keys) > 0 {
		relation = phpArraySet(relation, phpString("media"), media)
	}
	relation = phpArraySet(relation, phpString("firstimage"), phpString(firstImage))
	rm.Relation = relation

	internal := PHPValue{Type: 'a'}
	internal = phpArraySet(internal, phpString("cache"), phpBool(true))
	internal = phpArraySet(internal, phpString("toc"), phpBool(true))
	rm.Internal = internal
	return rm
}
